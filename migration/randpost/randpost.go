// Package randpost makes random Markdown posts, to compare two implementations on many
// inputs. A post has the constructs that people use in a post on microblog.pub.
package randpost

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// words are the words of a post. Some have characters that Markdown or HTML treat in a
// special way.
var words = strings.Fields(`the a post about Go and ActivityPub self-hosting it's great ` +
	`really (yes) 2026 café x_y 5*3 a&b <tag> "quoted" e-mail well-known co-op`)

// mention is a mention as the application writes it in the Markdown of a post.
const mention = `<span class="h-card"><a href="https://r.example/@bob" ` +
	`class="u-url mention">@<span>bob</span></a></span>`

// Post returns a random Markdown post of one to five blocks, separated by a blank line. A
// block is a paragraph, a list, a quote, a heading, a code block, a table or a rule. The
// text has emphasis, inline code, links, bare URLs, hashtags, mentions and hard line
// breaks. The same state of r gives the same post.
func Post(r *rand.Rand) string {
	blocks := make([]string, 1+r.IntN(5))
	for i := range blocks {
		blocks[i] = block(r)
	}
	return strings.Join(blocks, "\n\n")
}

// block returns one random block of a post.
func block(r *rand.Rand) string {
	switch p := r.Float64(); {
	case p < 0.45:
		text := inline(r, 3+r.IntN(38))
		if r.Float64() < 0.1 {
			text += "  \n" + inline(r, 5)
		}
		return text
	case p < 0.55:
		items := make([]string, 1+r.IntN(4))
		for i := range items {
			items[i] = "- " + inline(r, 1+r.IntN(6))
		}
		return strings.Join(items, "\n")
	case p < 0.62:
		items := make([]string, 1+r.IntN(3))
		start := 1 + 2*r.IntN(2)
		for i := range items {
			items[i] = fmt.Sprintf("%d. %s", start+i, inline(r, 3))
		}
		return strings.Join(items, "\n")
	case p < 0.66:
		return fmt.Sprintf("- %s\n  - %s\n- %s", inline(r, 3), inline(r, 2), inline(r, 2))
	case p < 0.74:
		return "> " + inline(r, 3+r.IntN(18))
	case p < 0.79:
		return strings.Repeat("#", 1+r.IntN(3)) + " " + inline(r, 3)
	case p < 0.85:
		return "```\nx := 1\n  y := x * 2\n```"
	case p < 0.89:
		return fmt.Sprintf("| a | b |\n|---|---|\n| %s | %s |", inline(r, 1), inline(r, 2))
	case p < 0.92:
		return "---"
	case p < 0.94:
		// A text that looks like the start of a list, which a converter must escape.
		return "1. not a list? " + inline(r, 3)
	case p < 0.96:
		return "+ " + inline(r, 2)
	default:
		return inline(r, 2) + " - " + inline(r, 2)
	}
}

// inline returns n random words, each of which can have a mark.
func inline(r *rand.Rand, n int) string {
	out := make([]string, n)
	for i := range out {
		w := words[r.IntN(len(words))]
		switch p := r.Float64(); {
		case p < 0.06:
			out[i] = "*" + w + "*"
		case p < 0.10:
			out[i] = "**" + w + "**"
		case p < 0.12:
			out[i] = "~~" + w + "~~"
		case p < 0.16:
			out[i] = "`" + w + "`"
		case p < 0.19:
			out[i] = fmt.Sprintf("[%s](https://example.com/%s)", w, w)
		case p < 0.21:
			out[i] = "https://go.dev/doc"
		case p < 0.25:
			out[i] = "#golang"
		case p < 0.27:
			out[i] = mention
		default:
			out[i] = w
		}
	}
	return strings.Join(out, " ")
}
