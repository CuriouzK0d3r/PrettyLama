package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

type capturedRequest struct {
	method string
	path   string
	auth   string
	body   map[string]any
}

func searchTestServer(t *testing.T, status int, results []ollama.WebSearchResult, captured *capturedRequest) *httptest.Server {
	t.Helper()
	origURL := ollama.WebSearchURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if captured != nil {
			captured.method = r.Method
			captured.path = r.URL.Path
			captured.auth = r.Header.Get("Authorization")
			body, _ := io.ReadAll(r.Body)
			json.Unmarshal(body, &captured.body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(ollama.WebSearchResponse{Results: results})
	}))
	ollama.WebSearchURL = ts.URL
	t.Cleanup(func() {
		ollama.WebSearchURL = origURL
		ts.Close()
	})
	return ts
}

func TestWebSearchRequestAndParse(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "test-key-123")

	canned := []ollama.WebSearchResult{
		{Title: "Ollama", URL: "https://ollama.com/", Content: "Chat & build with open models..."},
		{Title: "What is Ollama?", URL: "https://example.com/ollama", Content: "An intro article..."},
	}

	var cap capturedRequest
	searchTestServer(t, http.StatusOK, canned, &cap)

	results, err := ollama.WebSearch("what is ollama?", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cap.method != "POST" {
		t.Errorf("method = %s, want POST", cap.method)
	}
	if cap.auth != "Bearer test-key-123" {
		t.Errorf("auth = %q, want Bearer test-key-123", cap.auth)
	}
	if cap.body["query"] != "what is ollama?" {
		t.Errorf("query = %v", cap.body["query"])
	}
	if cap.body["max_results"] != float64(5) {
		t.Errorf("max_results = %v", cap.body["max_results"])
	}

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Title != "Ollama" || results[0].URL != "https://ollama.com/" {
		t.Errorf("bad first result: %+v", results[0])
	}
}

func TestWebSearchUnauthorized(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "bad-key")
	searchTestServer(t, http.StatusUnauthorized, nil, nil)

	_, err := ollama.WebSearch("q", 5)
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if !strings.Contains(err.Error(), "unauthorized") {
		t.Errorf("error should mention unauthorized: %v", err)
	}
}

func TestWebSearchMissingKey(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "")
	searchTestServer(t, http.StatusOK, nil, nil)

	_, err := ollama.WebSearch("q", 5)
	if err == nil {
		t.Fatal("expected error for missing key")
	}
	if !strings.Contains(err.Error(), "OLLAMA_API_KEY") {
		t.Errorf("error should mention OLLAMA_API_KEY: %v", err)
	}
}

func searchChatApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	return a
}

func TestSearchCommandRequiresQuery(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	a := searchChatApp(t)

	a.input.SetValue("/search")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.searching {
		t.Error("empty query should not start search")
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "Usage") {
		t.Fatalf("expected usage message, got %+v", a.messages)
	}
}

func TestSearchCommandRequiresKey(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "")
	searchTestServer(t, http.StatusOK, nil, nil)
	a := searchChatApp(t)

	a.input.SetValue("/search go release notes")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.searching {
		t.Error("missing key should not start search")
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "OLLAMA_API_KEY") {
		t.Fatalf("expected API key guidance, got %+v", a.messages)
	}
}

func TestSearchFlow(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	canned := []ollama.WebSearchResult{
		{Title: "Go 1.26 Release Notes", URL: "https://go.dev/doc/go1.26", Content: "Go 1.26 introduces..."},
	}
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, canned, &cap)
	a := searchChatApp(t)

	a.input.SetValue("/search \"go release notes\"")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !a.searching {
		t.Fatal("expected searching state after /search")
	}
	if a.searchQuery != "go release notes" {
		t.Errorf("searchQuery = %q, want %q (quotes stripped)", a.searchQuery, "go release notes")
	}

	view := stripANSI(a.View())
	if !strings.Contains(view, "Searching the web") {
		t.Error("view missing searching indicator")
	}
	if !strings.Contains(view, "go release notes") {
		t.Error("view missing query")
	}

	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.messages) != 0 {
		t.Error("enter should be blocked while searching")
	}

	a.Update(searchDoneMsg{query: "go release notes", results: canned})

	if a.searching {
		t.Error("searching should be false after completion")
	}
	if len(a.messages) != 1 {
		t.Fatalf("expected results message, got %d", len(a.messages))
	}
	msg := a.messages[0]
	if msg.Role != "search" || msg.Content != "go release notes" || len(msg.Results) != 1 {
		t.Errorf("bad search message: %+v", msg)
	}

	view = stripANSI(a.View())
	for _, want := range []string{"Go 1.26 Release Notes", "go.dev/doc/go1.26"} {
		if !strings.Contains(view, want) {
			t.Errorf("results card missing %q", want)
		}
	}
	if strings.Contains(view, "Searching the web") {
		t.Error("searching bubble should be gone after completion")
	}
}

func TestSearchFlowError(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusInternalServerError, nil, nil)
	a := searchChatApp(t)

	a.input.SetValue("/search query")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	_, err := ollama.WebSearch("query", 5)
	if err == nil {
		t.Fatal("expected server error")
	}

	a.Update(searchDoneMsg{query: "query", err: err})

	if a.searching {
		t.Error("searching should be false after error")
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "Search failed") {
		t.Fatalf("expected failure message, got %+v", a.messages)
	}
}

func TestSearchEmptyResults(t *testing.T) {
	a := searchChatApp(t)
	a.messages = append(a.messages, ChatMessage{
		Role:    "search",
		Content: "obscure query",
		Results: nil,
	})
	a.refreshChatView()

	if !strings.Contains(stripANSI(a.View()), "No results found.") {
		t.Error("empty results card should say so")
	}
}

func TestSearchResultsTruncatedSnippet(t *testing.T) {
	a := searchChatApp(t)
	long := strings.Repeat("lorem ipsum dolor sit amet ", 40)
	a.messages = append(a.messages, ChatMessage{
		Role:    "search",
		Content: "q",
		Results: []ollama.WebSearchResult{{Title: "T", URL: "https://x/y", Content: long}},
	})
	a.refreshChatView()

	rendered := stripANSI(a.renderMessage(a.messages[0]))
	lines := strings.Split(rendered, "\n")
	maxSnippetLines := 0
	counting := false
	for _, ln := range lines {
		if strings.Contains(ln, "https://x/y") {
			counting = true
			continue
		}
		if counting {
			if strings.TrimSpace(ln) == "" || strings.Contains(ln, "╰") {
				break
			}
			maxSnippetLines++
		}
	}
	if maxSnippetLines > 4 {
		t.Errorf("snippet not truncated: %d lines", maxSnippetLines)
	}
}

func TestBuildAPIMessagesIncludesSearchContext(t *testing.T) {
	a := searchChatApp(t)
	a.systemPrompt = "be terse"
	a.messages = []ChatMessage{
		{Role: "user", Content: "find out about x"},
		{Role: "search", Content: "x", Results: []ollama.WebSearchResult{
			{Title: "About X", URL: "https://x.example", Content: "X is a thing."},
		}},
		{Role: "assistant", Content: "here is what I found"},
		{Role: "system", Content: "System prompt set: be terse"},
		{Role: "user", Content: "tell me more"},
	}

	msgs := a.buildAPIMessages()

	if len(msgs) != 5 {
		t.Fatalf("got %d messages, want 5", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Content != "be terse" {
		t.Errorf("first message should be system prompt: %+v", msgs[0])
	}
	searchIdx := -1
	for i, m := range msgs {
		if strings.Contains(m.Content, "Web search results for") {
			searchIdx = i
		}
	}
	if searchIdx == -1 {
		t.Fatal("search context missing from API messages")
	}
	m := msgs[searchIdx]
	if m.Role != "user" {
		t.Errorf("search context role = %s, want user", m.Role)
	}
	for _, want := range []string{`"x"`, "About X", "https://x.example", "X is a thing."} {
		if !strings.Contains(m.Content, want) {
			t.Errorf("search context missing %q: %q", want, m.Content)
		}
	}
}

func TestMessagesForSaveSkipsSearch(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "hi"},
		{Role: "search", Content: "q", Results: []ollama.WebSearchResult{{Title: "t"}}},
		{Role: "assistant", Content: "hello"},
	}

	msgs := a.messagesForSave()

	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	if msgs[0].Content != "hi" || msgs[1].Content != "hello" {
		t.Errorf("bad save contents: %+v", msgs)
	}
}

func TestSearchInCommandListAndHelp(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c == "/search" {
			found = true
		}
	}
	if !found {
		t.Error("/search missing from slashCommands (breaks tab autocomplete)")
	}

	a := searchChatApp(t)
	a.showHelp = true
	if !strings.Contains(stripANSI(a.View()), "/search [-n N] [-s] query") {
		t.Error("help panel missing /search row")
	}
}

func TestSearchTabCompletion(t *testing.T) {
	a := searchChatApp(t)
	a.input.SetValue("/sea")

	a.Update(tea.KeyMsg{Type: tea.KeyTab})

	if got := a.input.Value(); got != "/search " {
		t.Errorf("tab completion got %q, want %q", got, "/search ")
	}
}

func TestNewChatResetsSearchState(t *testing.T) {
	a := searchChatApp(t)
	a.searching = true
	a.searchQuery = "stale query"

	a.newChat()

	if a.searching || a.searchQuery != "" {
		t.Errorf("new chat did not reset search state: %v %q", a.searching, a.searchQuery)
	}
}

func cannedResults() []ollama.WebSearchResult {
	return []ollama.WebSearchResult{
		{Title: "Result One", URL: "https://one.example", Content: "First snippet."},
		{Title: "Result Two", URL: "https://two.example", Content: "Second snippet."},
	}
}

func runSearchCmd(t *testing.T, a *App, input string) searchDoneMsg {
	t.Helper()
	a.input.SetValue(input)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("expected search cmd for %q (state: searching=%v)", input, a.searching)
	}
	msg := cmd()
	done, ok := msg.(searchDoneMsg)
	if !ok {
		t.Fatalf("expected searchDoneMsg, got %T", msg)
	}
	a.Update(done)
	return done
}

func TestSearchCountFlagSeparate(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search -n 8 go release notes`)

	if a.searchCount != 8 {
		t.Errorf("searchCount = %d, want 8", a.searchCount)
	}
	if cap.body["max_results"] != float64(8) {
		t.Errorf("max_results = %v, want 8", cap.body["max_results"])
	}
}

func TestSearchCountFlagAttached(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search -n8 "rust vs go"`)

	if a.searchCount != 8 {
		t.Errorf("searchCount = %d, want 8", a.searchCount)
	}
	if cap.body["query"] != "rust vs go" {
		t.Errorf("query = %v, want %q", cap.body["query"], "rust vs go")
	}
	if cap.body["max_results"] != float64(8) {
		t.Errorf("max_results = %v, want 8", cap.body["max_results"])
	}
}

func TestSearchCountFlagLongForm(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search --num 3 query text`)

	if a.searchCount != 3 || cap.body["max_results"] != float64(3) {
		t.Errorf("count=%d max_results=%v, want 3", a.searchCount, cap.body["max_results"])
	}
}

func TestSearchCountClampedToMax(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search -n 25 query`)

	if a.searchCount != 10 {
		t.Errorf("searchCount = %d, want clamped 10", a.searchCount)
	}
	if cap.body["max_results"] != float64(10) {
		t.Errorf("max_results = %v, want 10", cap.body["max_results"])
	}
}

func TestSearchCountInvalid(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusOK, cannedResults(), nil)

	for _, input := range []string{
		`/search -n abc query`,
		`/search -n 0 query`,
		`/search -n -2 query`,
		`/search -n`,
		`/search --num`,
	} {
		a := searchChatApp(t)
		a.input.SetValue(input)
		a.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if a.searching {
			t.Errorf("%q: should not start search", input)
		}
		if len(a.messages) != 1 || !strings.Contains(strings.ToLower(a.messages[0].Content), "usage") {
			t.Errorf("%q: expected usage message, got %+v", input, a.messages)
		}
	}
}

func TestSearchCountStickyForSession(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search -n 9 first query`)
	runSearchCmd(t, a, `/search second query`)

	if cap.body["query"] != "second query" {
		t.Errorf("query = %v", cap.body["query"])
	}
	if cap.body["max_results"] != float64(9) {
		t.Errorf("sticky count lost: max_results = %v, want 9", cap.body["max_results"])
	}
}

func TestSearchCountEnvDefault(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	t.Setenv("PRETTYLAMA_SEARCH_RESULTS", "7")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search anything`)

	if cap.body["max_results"] != float64(7) {
		t.Errorf("max_results = %v, want 7 from env", cap.body["max_results"])
	}
}

func TestSearchCountEnvInvalidFallsBackToDefault(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	t.Setenv("PRETTYLAMA_SEARCH_RESULTS", "not-a-number")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search anything`)

	if cap.body["max_results"] != float64(5) {
		t.Errorf("max_results = %v, want default 5", cap.body["max_results"])
	}
}

func TestSearchFlagDoesNotEatNormalQueries(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search 5 best languages`)

	if cap.body["query"] != "5 best languages" {
		t.Errorf("query = %v, want %q", cap.body["query"], "5 best languages")
	}
	if cap.body["max_results"] != float64(5) {
		t.Errorf("max_results = %v, want default 5", cap.body["max_results"])
	}
}

func TestSearchFlagPrefixWordNotTreatedAsFlag(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)
	a := searchChatApp(t)

	runSearchCmd(t, a, `/search -new go framework`)

	if cap.body["query"] != "-new go framework" {
		t.Errorf("query = %v, want %q", cap.body["query"], "-new go framework")
	}
}

func TestSearchResultsCardShowsCount(t *testing.T) {
	a := searchChatApp(t)
	a.messages = append(a.messages, ChatMessage{
		Role:    "search",
		Content: "some query",
		Results: cannedResults(),
	})
	a.refreshChatView()

	if !strings.Contains(stripANSI(a.View()), "2 results") {
		t.Error("results card missing result count")
	}
}

func TestSearchingBubbleShowsUpToCount(t *testing.T) {
	a := searchChatApp(t)
	a.searchCount = 8
	a.searching = true
	a.searchQuery = "anything"
	a.refreshChatView()

	if !strings.Contains(stripANSI(a.View()), "up to 8") {
		t.Error("searching bubble missing count note")
	}
}

func TestSearchSummarizeFlagStartsStream(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusOK, cannedResults(), nil)
	a := searchChatApp(t)

	a.input.SetValue(`/search -s "go release notes"`)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected search cmd")
	}
	msg := cmd()
	done, ok := msg.(searchDoneMsg)
	if !ok {
		t.Fatalf("expected searchDoneMsg, got %T", msg)
	}
	if !done.summarize {
		t.Error("summarize flag not carried in msg")
	}

	a.Update(done)

	if !a.streaming {
		t.Error("summarize should start streaming")
	}
	if !a.summarizing {
		t.Error("summarizing phase flag not set")
	}
	if len(a.messages) != 1 || a.messages[0].Role != "search" {
		t.Fatalf("expected search message only, got %+v", a.messages)
	}

	view := stripANSI(a.View())
	if !strings.Contains(view, "Summarizing results") {
		t.Error("streaming bubble missing summarizing label")
	}
}

func TestSearchSummarizeLongFlagAndCombined(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	var cap capturedRequest
	searchTestServer(t, http.StatusOK, cannedResults(), &cap)

	a := searchChatApp(t)
	a.input.SetValue(`/search --summarize -n 7 big news`)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	done := cmd().(searchDoneMsg)
	if !done.summarize || done.query != "big news" {
		t.Errorf("bad parse: %+v", done)
	}
	if cap.body["max_results"] != float64(7) {
		t.Errorf("max_results = %v, want 7", cap.body["max_results"])
	}
	a.Update(done)
	if !a.summarizing {
		t.Error("long flag should trigger summarize")
	}

	b := searchChatApp(t)
	b.input.SetValue(`/search -n 3 -s other query`)
	_, cmd2 := b.Update(tea.KeyMsg{Type: tea.KeyEnter})
	done2 := cmd2().(searchDoneMsg)
	if !done2.summarize || done2.query != "other query" {
		t.Errorf("bad parse: %+v", done2)
	}
	if cap.body["max_results"] != float64(3) {
		t.Errorf("max_results = %v, want 3", cap.body["max_results"])
	}
}

func TestSearchSummarizeNotSticky(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusOK, cannedResults(), nil)
	a := searchChatApp(t)

	a.input.SetValue(`/search -s first query`)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.Update(cmd().(searchDoneMsg))
	if !a.summarizing {
		t.Fatal("first search should summarize")
	}

	// simulate stream completing
	a.streaming = false
	a.streamingRaw.WriteString("digest text")
	a.finalizeStreamMessage(nil)
	if a.summarizing {
		t.Error("finalize should reset summarizing")
	}

	a.input.SetValue(`/search second query`)
	_, cmd2 := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	done2 := cmd2().(searchDoneMsg)
	if done2.summarize {
		t.Error("-s should not be sticky")
	}
	a.Update(done2)
	if a.summarizing {
		t.Error("second search without -s should not summarize")
	}
}

func TestSearchSummarizeSearchErrorNoStream(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusInternalServerError, nil, nil)
	a := searchChatApp(t)

	a.input.SetValue(`/search -s query`)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	done := cmd().(searchDoneMsg)
	if done.err == nil {
		t.Fatal("expected error")
	}
	a.Update(done)

	if a.streaming || a.summarizing {
		t.Error("search failure should not start summarize stream")
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "Search failed") {
		t.Fatalf("expected failure message, got %+v", a.messages)
	}
}

func TestStaleSearchCompletionDropped(t *testing.T) {
	a := searchChatApp(t)
	a.searching = false // e.g. ctrl+n arrived mid-search

	a.Update(searchDoneMsg{query: "old query", results: cannedResults()})

	if len(a.messages) != 0 {
		t.Errorf("stale completion should be dropped, got %+v", a.messages)
	}
}

func TestSummarizeStatusWords(t *testing.T) {
	a := searchChatApp(t)
	a.summarizing = true
	a.streaming = true
	a.refreshChatView()

	view := stripANSI(a.View())
	if !strings.Contains(view, "Summarizing") {
		t.Error("input status missing Summarizing")
	}
}

func TestSearchingBubbleShowsSummarizeNote(t *testing.T) {
	a := searchChatApp(t)
	a.searching = true
	a.searchQuery = "anything"
	a.searchSummarize = true
	a.refreshChatView()

	if !strings.Contains(stripANSI(a.View()), "summarize") {
		t.Error("searching bubble missing summarize note")
	}
}

func TestSearchUsageMentionsSummarizeFlag(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	a := searchChatApp(t)

	a.input.SetValue("/search")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "-s") {
		t.Fatalf("usage should mention -s flag, got %+v", a.messages)
	}
}

func TestParseSearchArgs(t *testing.T) {
	cases := []struct {
		in        string
		query     string
		count     int
		countSet  bool
		summarize bool
		wantErr   bool
	}{
		{in: `-s hello world`, query: "hello world", summarize: true},
		{in: `hello -s world`, query: "hello world", summarize: true},
		{in: `-n 8 -s "quoted query"`, query: "quoted query", count: 8, countSet: true, summarize: true},
		{in: `-s -n2 compact`, query: "compact", count: 2, countSet: true, summarize: true},
		{in: `--summarize`, query: "", summarize: true},
		{in: `-n`, wantErr: true},
		{in: `-n x q`, wantErr: true},
		{in: `-new framework`, query: "-new framework"},
	}
	for _, tc := range cases {
		got, err := parseSearchArgs(strings.Fields(tc.in))
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if got.query != tc.query || got.count != tc.count || got.countSet != tc.countSet || got.summarize != tc.summarize {
			t.Errorf("%q: got %+v", tc.in, got)
		}
	}
}

// chatTestServer serves a fake /api/chat that streams fixed tokens.
func chatTestServer(t *testing.T, tokens []string, captured *map[string]any) *httptest.Server {
	t.Helper()
	origURL := ollama.BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if captured != nil {
			body, _ := io.ReadAll(r.Body)
			json.Unmarshal(body, captured)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, tok := range tokens {
			resp := map[string]any{
				"model":      "fake",
				"created_at": "now",
				"message":    map[string]any{"role": "assistant", "content": tok},
				"done":       false,
			}
			json.NewEncoder(w).Encode(resp)
		}
		fin := map[string]any{
			"model":      "fake",
			"created_at": "now",
			"message":    map[string]any{"role": "assistant", "content": ""},
			"done":       true,
		}
		json.NewEncoder(w).Encode(fin)
	}))
	ollama.BaseURL = ts.URL
	t.Cleanup(func() {
		ollama.BaseURL = origURL
		ts.Close()
	})
	return ts
}

func TestSearchSummarizeEndToEndPipeline(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "k")
	searchTestServer(t, http.StatusOK, cannedResults(), nil)

	var chatReq map[string]any
	tokens := []string{"Go 1.26 brings ", "swiss table maps ", "and runtime wins [1]."}
	chatTestServer(t, tokens, &chatReq)

	a := searchChatApp(t)
	a.chatModel = "llama3.2"

	a.input.SetValue(`/search -s "go 1.26"`)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.Update(cmd().(searchDoneMsg))

	if !a.streaming || !a.summarizing {
		t.Fatal("expected summarize stream to start")
	}

	// drain the stream: each cmd() blocks until the next event arrives
	for i := 0; i < 20 && a.streaming; i++ {
		next := a.waitForStream()()
		a.Update(next)
	}

	if a.streaming {
		t.Fatal("stream did not finish")
	}
	if a.summarizing {
		t.Error("summarizing should reset after finalize")
	}
	if len(a.messages) != 2 {
		t.Fatalf("expected search + assistant messages, got %d", len(a.messages))
	}
	last := a.messages[1]
	if last.Role != "assistant" || last.Content != "Go 1.26 brings swiss table maps and runtime wins [1]." {
		t.Errorf("bad summary message: %+v", last)
	}

	// request sent to the model must contain search context + instruction
	var reqBody struct {
		Messages []ollama.Message `json:"messages"`
	}
	raw, _ := json.Marshal(chatReq)
	json.Unmarshal(raw, &reqBody)
	joined := ""
	for _, m := range reqBody.Messages {
		joined += m.Role + ": " + m.Content + "\n"
	}
	if !strings.Contains(joined, "Web search results for \"go 1.26\"") {
		t.Errorf("chat request missing search context:\n%s", joined)
	}
	if !strings.Contains(joined, "Result One") || !strings.Contains(joined, "https://two.example") {
		t.Errorf("chat request missing result contents:\n%s", joined)
	}
	if !strings.Contains(joined, "Summarize the key findings") {
		t.Errorf("chat request missing summarize instruction:\n%s", joined)
	}

	// the synthetic instruction must not appear in the visible transcript
	for _, m := range a.messages {
		if strings.Contains(m.Content, "Summarize the key findings") {
			t.Errorf("synthetic instruction leaked into chat: %+v", m)
		}
	}
}
