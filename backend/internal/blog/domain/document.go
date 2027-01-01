package domain

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	MaxDocumentBytes = 1 << 20
	MaxNodeDepth     = 32
	wordsPerMinute   = 200
)

type Mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

type Node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []Node         `json:"content,omitempty"`
	Marks   []Mark         `json:"marks,omitempty"`
	Text    string         `json:"text,omitempty"`
}

type Document struct {
	Type    string `json:"type"`
	Content []Node `json:"content,omitempty"`
}

func ParseDocument(raw []byte) (Document, error) {
	if len(raw) == 0 {
		return Document{Type: "doc"}, nil
	}
	if len(raw) > MaxDocumentBytes {
		return Document{}, kernel.ValidationError{
			Field:   "content",
			Code:    "too_large",
			Message: "the document exceeds the one megabyte limit",
		}
	}

	var document Document
	if err := json.Unmarshal(raw, &document); err != nil {
		return Document{}, kernel.ValidationError{
			Field:   "content",
			Code:    "malformed",
			Message: "the document is not valid Tiptap JSON",
		}
	}

	if document.Type != "doc" {
		return Document{}, kernel.ValidationError{
			Field:   "content",
			Code:    "not_a_document",
			Message: "the root node must be of type doc",
		}
	}

	if depth(document.Content, 1) > MaxNodeDepth {
		return Document{}, kernel.ValidationError{
			Field:   "content",
			Code:    "too_deep",
			Message: "the document is nested too deeply",
		}
	}

	return document, nil
}

func (d Document) Encode() ([]byte, error) {
	encoded, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("encode document: %w", err)
	}
	return encoded, nil
}

func depth(nodes []Node, current int) int {
	deepest := current
	for i := range nodes {
		if found := depth(nodes[i].Content, current+1); found > deepest {
			deepest = found
		}
	}
	return deepest
}

var codeLanguagePattern = regexp.MustCompile(`^[a-z0-9+#_-]{1,24}$`)

type renderer struct {
	builder strings.Builder
}

func (d Document) RenderHTML() string {
	r := &renderer{}
	r.children(d.Content)
	return r.builder.String()
}

func (r *renderer) children(nodes []Node) {
	for i := range nodes {
		r.node(nodes[i])
	}
}

func (r *renderer) node(node Node) {
	switch node.Type {
	case "text":
		r.text(node)
	case "paragraph":
		r.wrap("p", node.Content)
	case "heading":
		r.heading(node)
	case "bulletList":
		r.wrap("ul", node.Content)
	case "orderedList":
		r.orderedList(node)
	case "listItem":
		r.wrap("li", node.Content)
	case "blockquote":
		r.wrap("blockquote", node.Content)
	case "codeBlock":
		r.codeBlock(node)
	case "horizontalRule":
		r.builder.WriteString("<hr>")
	case "hardBreak":
		r.builder.WriteString("<br>")
	case "image":
		r.image(node)
	default:
		r.children(node.Content)
	}
}

func (r *renderer) wrap(tag string, content []Node) {
	r.builder.WriteString("<" + tag + ">")
	r.children(content)
	r.builder.WriteString("</" + tag + ">")
}

func (r *renderer) heading(node Node) {
	level := attrInt(node.Attrs, "level", 2)
	if level < 2 {
		level = 2
	}
	if level > 6 {
		level = 6
	}
	r.wrap(fmt.Sprintf("h%d", level), node.Content)
}

func (r *renderer) orderedList(node Node) {
	start := attrInt(node.Attrs, "start", 1)
	if start > 1 {
		fmt.Fprintf(&r.builder, `<ol start="%d">`, start)
	} else {
		r.builder.WriteString("<ol>")
	}
	r.children(node.Content)
	r.builder.WriteString("</ol>")
}

func (r *renderer) codeBlock(node Node) {
	language := strings.ToLower(strings.TrimSpace(attrString(node.Attrs, "language")))

	if codeLanguagePattern.MatchString(language) {
		r.builder.WriteString(`<pre><code class="language-` + language + `">`)
	} else {
		r.builder.WriteString("<pre><code>")
	}

	for i := range node.Content {
		r.builder.WriteString(html.EscapeString(node.Content[i].Text))
	}

	r.builder.WriteString("</code></pre>")
}

func (r *renderer) image(node Node) {
	source, ok := safeImageSource(attrString(node.Attrs, "src"))
	if !ok {
		return
	}

	alt := html.EscapeString(attrString(node.Attrs, "alt"))
	title := attrString(node.Attrs, "title")

	r.builder.WriteString(`<figure><img src="` + html.EscapeString(source) + `" alt="` + alt + `" loading="lazy">`)
	if title != "" {
		r.builder.WriteString("<figcaption>" + html.EscapeString(title) + "</figcaption>")
	}
	r.builder.WriteString("</figure>")
}

func (r *renderer) text(node Node) {
	opened := make([]string, 0, len(node.Marks))

	for _, mark := range node.Marks {
		switch mark.Type {
		case "bold", "strong":
			r.builder.WriteString("<strong>")
			opened = append(opened, "strong")
		case "italic", "em":
			r.builder.WriteString("<em>")
			opened = append(opened, "em")
		case "strike":
			r.builder.WriteString("<s>")
			opened = append(opened, "s")
		case "underline":
			r.builder.WriteString("<u>")
			opened = append(opened, "u")
		case "code":
			r.builder.WriteString("<code>")
			opened = append(opened, "code")
		case "link":
			href, ok := safeLinkHref(attrString(mark.Attrs, "href"))
			if !ok {
				continue
			}
			r.builder.WriteString(`<a href="` + html.EscapeString(href) +
				`" rel="noopener noreferrer nofollow" target="_blank">`)
			opened = append(opened, "a")
		}
	}

	r.builder.WriteString(html.EscapeString(node.Text))

	for i := len(opened) - 1; i >= 0; i-- {
		r.builder.WriteString("</" + opened[i] + ">")
	}
}

func safeLinkHref(raw string) (string, bool) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return "", false
	}
	if strings.HasPrefix(candidate, "/") && !strings.HasPrefix(candidate, "//") {
		return candidate, true
	}
	if strings.HasPrefix(candidate, "#") {
		return candidate, true
	}

	parsed, err := url.Parse(candidate)
	if err != nil {
		return "", false
	}

	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "mailto":
		return parsed.String(), true
	default:
		return "", false
	}
}

func safeImageSource(raw string) (string, bool) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return "", false
	}
	if strings.HasPrefix(candidate, "/") && !strings.HasPrefix(candidate, "//") {
		return candidate, true
	}

	parsed, err := url.Parse(candidate)
	if err != nil {
		return "", false
	}

	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.String(), true
	default:
		return "", false
	}
}

func attrString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	if value, ok := attrs[key].(string); ok {
		return value
	}
	return ""
}

func attrInt(attrs map[string]any, key string, fallback int) int {
	if attrs == nil {
		return fallback
	}
	switch value := attrs[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return fallback
	}
}

func (d Document) PlainText() string {
	var builder strings.Builder
	collectText(d.Content, &builder)
	return builder.String()
}

func collectText(nodes []Node, builder *strings.Builder) {
	for i := range nodes {
		if nodes[i].Text != "" {
			builder.WriteString(nodes[i].Text)
			builder.WriteByte(' ')
		}
		collectText(nodes[i].Content, builder)
	}
}

func (d Document) WordCount() int {
	return len(strings.Fields(d.PlainText()))
}

func (d Document) ReadingMinutes() int {
	minutes := (d.WordCount() + wordsPerMinute - 1) / wordsPerMinute
	if minutes < 1 {
		return 1
	}
	return minutes
}
