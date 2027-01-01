package domain

import (
	"strings"
	"testing"
)

func render(t *testing.T, raw string) string {
	t.Helper()

	document, err := ParseDocument([]byte(raw))
	if err != nil {
		t.Fatalf("ParseDocument failed: %v", err)
	}
	return document.RenderHTML()
}

func TestParagraphsAndMarksRender(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"plain "},
        {"type":"text","text":"bold","marks":[{"type":"bold"}]},
        {"type":"text","text":" and ","marks":[]},
        {"type":"text","text":"code","marks":[{"type":"code"}]}
      ]}]}`)

	want := "<p>plain <strong>bold</strong> and <code>code</code></p>"
	if html != want {
		t.Errorf("html = %q, want %q", html, want)
	}
}

func TestTextIsEscaped(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"<script>alert(1)</script>"}
      ]}]}`)

	if strings.Contains(html, "<script>") {
		t.Fatalf("a script tag survived rendering: %q", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Errorf("html = %q, want the text escaped", html)
	}
}

func TestUnknownNodeTypesAreDropped(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"evilNode","content":[{"type":"text","text":"kept"}]},
      {"type":"iframe","attrs":{"src":"https://evil.example"}}
    ]}`)

	if strings.Contains(html, "iframe") || strings.Contains(html, "evilNode") {
		t.Fatalf("an unknown node leaked into the output: %q", html)
	}
	if !strings.Contains(html, "kept") {
		t.Errorf("html = %q, want the nested text preserved", html)
	}
}

func TestDangerousLinkSchemesAreRefused(t *testing.T) {
	cases := []string{
		"javascript:alert(1)",
		"JaVaScRiPt:alert(1)",
		"data:text/html;base64,PHNjcmlwdD4=",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
	}

	for _, href := range cases {
		t.Run(href, func(t *testing.T) {
			html := render(t, `{"type":"doc","content":[
              {"type":"paragraph","content":[
                {"type":"text","text":"click","marks":[{"type":"link","attrs":{"href":"`+href+`"}}]}
              ]}]}`)

			if strings.Contains(html, "<a ") {
				t.Errorf("a link with href %q was rendered: %q", href, html)
			}
			if !strings.Contains(html, "click") {
				t.Errorf("the link text was lost: %q", html)
			}
		})
	}
}

func TestSafeLinksAreRenderedHardened(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"site","marks":[{"type":"link","attrs":{"href":"https://example.com/x?a=1"}}]}
      ]}]}`)

	for _, want := range []string{`href="https://example.com/x?a=1"`, `rel="noopener noreferrer nofollow"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html = %q, want it to contain %q", html, want)
		}
	}
}

func TestRelativeLinksAreAllowed(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"internal","marks":[{"type":"link","attrs":{"href":"/en/projects"}}]}
      ]}]}`)

	if !strings.Contains(html, `href="/en/projects"`) {
		t.Errorf("html = %q, want a relative link", html)
	}
}

func TestProtocolRelativeLinksAreRefused(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"x","marks":[{"type":"link","attrs":{"href":"//evil.example/path"}}]}
      ]}]}`)

	if strings.Contains(html, "evil.example") {
		t.Errorf("a protocol-relative link was rendered: %q", html)
	}
}

func TestImageSourcesAreConstrained(t *testing.T) {
	blocked := render(t, `{"type":"doc","content":[
      {"type":"image","attrs":{"src":"javascript:alert(1)","alt":"x"}}]}`)
	if strings.Contains(blocked, "<img") {
		t.Errorf("an image with a javascript source was rendered: %q", blocked)
	}

	allowed := render(t, `{"type":"doc","content":[
      {"type":"image","attrs":{"src":"/media/a/b.png","alt":"A \"quoted\" alt"}}]}`)
	if !strings.Contains(allowed, `src="/media/a/b.png"`) {
		t.Errorf("html = %q, want the relative image source", allowed)
	}
	if strings.Contains(allowed, `alt="A "quoted" alt"`) {
		t.Errorf("the alt attribute was not escaped: %q", allowed)
	}
	if !strings.Contains(allowed, "loading=\"lazy\"") {
		t.Errorf("html = %q, want lazy loading", allowed)
	}
}

func TestCodeBlockLanguageIsConstrained(t *testing.T) {
	safe := render(t, `{"type":"doc","content":[
      {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"package main"}]}]}`)
	if !strings.Contains(safe, `class="language-go"`) {
		t.Errorf("html = %q, want a language class", safe)
	}

	hostile := render(t, `{"type":"doc","content":[
      {"type":"codeBlock","attrs":{"language":"go\" onload=\"alert(1)"},"content":[{"type":"text","text":"x"}]}]}`)
	if strings.Contains(hostile, "onload") {
		t.Errorf("an attribute injection survived: %q", hostile)
	}
	if !strings.Contains(hostile, "<pre><code>") {
		t.Errorf("html = %q, want a plain code block", hostile)
	}
}

func TestCodeBlockContentIsEscaped(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"codeBlock","content":[{"type":"text","text":"if a < b && c > d {}"}]}]}`)

	if strings.Contains(html, "<b") || strings.Contains(html, "&& c >") {
		t.Errorf("code content was not escaped: %q", html)
	}
	if !strings.Contains(html, "&lt; b &amp;&amp; c &gt;") {
		t.Errorf("html = %q, want escaped code", html)
	}
}

func TestHeadingLevelsAreClamped(t *testing.T) {
	demoted := render(t, `{"type":"doc","content":[
      {"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Title"}]}]}`)
	if !strings.Contains(demoted, "<h2>") {
		t.Errorf("html = %q, want h1 demoted to h2 so the page keeps one h1", demoted)
	}

	clamped := render(t, `{"type":"doc","content":[
      {"type":"heading","attrs":{"level":99},"content":[{"type":"text","text":"Deep"}]}]}`)
	if !strings.Contains(clamped, "<h6>") {
		t.Errorf("html = %q, want the level clamped to h6", clamped)
	}
}

func TestListsAndQuotesRender(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"bulletList","content":[
        {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]}
      ]},
      {"type":"orderedList","attrs":{"start":3},"content":[
        {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"three"}]}]}
      ]},
      {"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"quoted"}]}]},
      {"type":"horizontalRule"}
    ]}`)

	for _, want := range []string{"<ul><li><p>one</p></li></ul>", `<ol start="3">`, "<blockquote><p>quoted</p></blockquote>", "<hr>"} {
		if !strings.Contains(html, want) {
			t.Errorf("html = %q, want it to contain %q", html, want)
		}
	}
}

func TestPersianContentIsPreserved(t *testing.T) {
	html := render(t, `{"type":"doc","content":[
      {"type":"paragraph","content":[{"type":"text","text":"سلام دنیا"}]}]}`)

	if !strings.Contains(html, "سلام دنیا") {
		t.Errorf("html = %q, want the Persian text preserved", html)
	}
}

func TestReadingTimeAndWordCount(t *testing.T) {
	words := make([]string, 450)
	for i := range words {
		words[i] = "word"
	}

	document, err := ParseDocument([]byte(`{"type":"doc","content":[
      {"type":"paragraph","content":[{"type":"text","text":"` + strings.Join(words, " ") + `"}]}]}`))
	if err != nil {
		t.Fatalf("ParseDocument failed: %v", err)
	}

	if got := document.WordCount(); got != 450 {
		t.Errorf("WordCount() = %d, want 450", got)
	}
	if got := document.ReadingMinutes(); got != 3 {
		t.Errorf("ReadingMinutes() = %d, want 3", got)
	}
}

func TestEmptyDocumentStillReadsAsOneMinute(t *testing.T) {
	document, err := ParseDocument(nil)
	if err != nil {
		t.Fatalf("ParseDocument failed: %v", err)
	}
	if got := document.ReadingMinutes(); got != 1 {
		t.Errorf("ReadingMinutes() = %d, want 1", got)
	}
}

func TestMalformedDocumentsAreRejected(t *testing.T) {
	cases := map[string]string{
		"not json":    `{"type":`,
		"wrong root":  `{"type":"paragraph"}`,
		"json array":  `[{"type":"doc"}]`,
		"json string": `"doc"`,
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDocument([]byte(raw)); err == nil {
				t.Errorf("ParseDocument(%q) was accepted", raw)
			}
		})
	}
}

func TestOversizedDocumentIsRejected(t *testing.T) {
	oversized := make([]byte, MaxDocumentBytes+1)
	if _, err := ParseDocument(oversized); err == nil {
		t.Error("an oversized document was accepted")
	}
}

func TestDeeplyNestedDocumentIsRejected(t *testing.T) {
	var builder strings.Builder
	builder.WriteString(`{"type":"doc","content":[`)
	depth := MaxNodeDepth + 5
	for range depth {
		builder.WriteString(`{"type":"blockquote","content":[`)
	}
	builder.WriteString(`{"type":"text","text":"deep"}`)
	for range depth {
		builder.WriteString(`]}`)
	}
	builder.WriteString(`]}`)

	if _, err := ParseDocument([]byte(builder.String())); err == nil {
		t.Error("a deeply nested document was accepted")
	}
}
