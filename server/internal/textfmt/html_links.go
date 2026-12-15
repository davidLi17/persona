package textfmt

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

const maxHTMLLinks = 30

// WithHTMLLinks appends the distinct anchor destinations in document order.
// The tokenizer decodes HTML entities. Never resolve, fetch or rewrite the href.
func WithHTMLLinks(body, markup string) string {
	if markup == "" {
		return body
	}
	seen := make(map[string]bool)
	var links, label strings.Builder
	var href, fallback string
	finish := func() {
		if href == "" {
			return
		}
		name := OneLine(FirstNonEmpty(label.String(), fallback, "link"))
		fmt.Fprintf(&links, "\n- %s (%s)", Clip(name, 160), href)
		href, fallback = "", ""
		label.Reset()
	}

	z := html.NewTokenizer(strings.NewReader(markup))
	hidden := ""
	for {
		switch z.Next() {
		case html.ErrorToken:
			finish()
			if links.Len() == 0 {
				return body
			}
			if more := len(seen) - maxHTMLLinks; more > 0 {
				fmt.Fprintf(&links, "\n(%d more links omitted)", more)
			}
			return body + "\n\nHTML links (untrusted message data):" + links.String()
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := z.Token()
			switch tag.Data {
			case "script", "style", "title":
				hidden = tag.Data
			case "a":
				finish() // also handles a missing </a>
				dest := strings.TrimSpace(linkAttr(tag, "href"))
				scheme, _, _ := strings.Cut(dest, ":")
				if dest == "" || seen[dest] || strings.HasPrefix(dest, "#") || strings.ContainsFunc(dest, unicode.IsControl) {
					continue
				}
				switch strings.ToLower(scheme) {
				case "mailto", "javascript", "data", "vbscript":
					continue
				}
				seen[dest] = true
				if len(seen) <= maxHTMLLinks {
					href = dest
					fallback = FirstNonEmpty(linkAttr(tag, "aria-label"), linkAttr(tag, "title"))
				}
			case "img":
				if href != "" && fallback == "" {
					fallback = linkAttr(tag, "alt")
				}
			case "br":
				if href != "" {
					label.WriteByte(' ')
				}
			}
		case html.TextToken:
			if href != "" && hidden == "" {
				label.Write(z.Text())
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == "a" {
				finish()
			} else if string(name) == hidden {
				hidden = ""
			}
		}
	}
}

func linkAttr(tag html.Token, key string) string {
	for _, attr := range tag.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
