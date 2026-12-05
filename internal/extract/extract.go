// Package extract turns fetched pages into readable text.
package extract

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	readability "codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"
)

// Text returns readable text for body. HTML is reduced to its article
// content with links and tables kept; other content types are returned as is.
func Text(body []byte, contentType, finalURL string) (string, error) {
	if !strings.Contains(strings.ToLower(contentType), "html") {
		return string(body), nil
	}
	pageURL, _ := url.Parse(finalURL)
	article, extractErr := readability.FromReader(bytes.NewReader(body), pageURL)
	node, parseErr := html.Parse(bytes.NewReader(body))
	if parseErr != nil {
		return "", fmt.Errorf("cannot parse page")
	}
	if extractErr == nil && article.Node != nil {
		node = article.Node
	}
	// Prefer semantic content on small pages where article extraction is inconclusive.
	if main := findContent(node); main != nil {
		node = main
	}
	return renderText(node, pageURL), nil
}

func findContent(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && (n.Data == "main" || n.Data == "article") {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findContent(c); found != nil {
			return found
		}
	}
	return nil
}

func renderText(root *html.Node, base *url.URL) string {
	var walk func(*html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return strings.Join(strings.Fields(n.Data), " ")
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "nav", "footer", "header", "aside", "noscript", "head":
				return ""
			}
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			s := walk(c)
			if s != "" {
				b.WriteString(s)
				b.WriteString(" ")
			}
		}
		text := strings.TrimSpace(b.String())
		if n.Type == html.ElementNode {
			if n.Data == "a" {
				for _, a := range n.Attr {
					if a.Key == "href" {
						u, err := url.Parse(a.Val)
						if err == nil {
							u = base.ResolveReference(u)
							if u.Scheme == "http" || u.Scheme == "https" {
								return "[" + text + "](" + u.String() + ")"
							}
						}
					}
				}
			}
			switch n.Data {
			case "p", "div", "h1", "h2", "h3", "h4", "li", "tr", "section", "article", "main":
				return text + "\n"
			case "th", "td":
				return text + " |"
			case "br":
				return "\n"
			}
		}
		return text
	}
	return strings.TrimSpace(walk(root))
}
