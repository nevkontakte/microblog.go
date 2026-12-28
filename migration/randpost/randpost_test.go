package randpost_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/nevkontakte/microblog.go/migration/randpost"
)

func TestPostIsReproducible(t *testing.T) {
	first := randpost.Post(rand.New(rand.NewPCG(1, 2)))
	second := randpost.Post(rand.New(rand.NewPCG(1, 2)))
	if first != second {
		t.Errorf("want: randpost.Post returns the same post for the same seed; got: %q and %q",
			first, second)
	}
}

func TestPostsHaveEachConstruct(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var posts strings.Builder
	for range 1000 {
		posts.WriteString(randpost.Post(r) + "\n\n")
	}
	constructs := []string{
		"\n- ", "\n  - ", "\n1. ", "\n> ", "\n# ", "\n```\n", "\n| a | b |", "\n---\n",
		"\n+ ", "  \n", "**", "~~", "`", "](https://example.com/", "https://go.dev/doc",
		"#golang", `class="u-url mention"`,
	}
	for _, construct := range constructs {
		if !strings.Contains("\n"+posts.String(), construct) {
			t.Errorf("want: 1000 posts of randpost.Post contain %q; got: none", construct)
		}
	}
}
