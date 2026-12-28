// Port of the output of mf2py 1.1.3 (rulebook §1), on top of willnorris.com/go/microformats.
// The file NOTICE gives the license notice of mf2py.

// Package mf2py parses microformats2 into the form that the Python library mf2py 1.1.3
// gives.
package mf2py

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	mf2 "willnorris.com/go/microformats"
)

// Parse parses the microformats2 of doc. base is the URL of the page, against which Parse
// resolves the relative URLs. With a nil base, Parse keeps an absolute URL as it is, but
// gives a relative URL as an absolute path: "photo.jpg" becomes "/photo.jpg".
//
// The result has the JSON form of mf2py.parse of mf2py 1.1.3, which the original stores
// in the database: the keys "items", "rels" and "rel-urls", and "alternates" when doc has
// a link with the rel "alternate". Its values have the types that encoding/json makes for
// any: string, []any and map[string]any.
//
// The Go module follows the current microformats2 spec. Parse changes its output in the
// three ways where mf2py 1.1.3 differs, and which the application reads
// (ADR 0073):
//   - A photo with an alt text is the URL alone, not {"value", "alt"}.
//   - The value of a dt-* property that is a full date and time is normalized as mf2py
//     does: a 12-hour time becomes a 24-hour time, and an ordinal date (YYYY-DDD) a
//     calendar date.
//   - "alternates" lists each <a>, <area> and <link> element with the rel "alternate".
//
// The output also differs from that of mf2py 1.1.3 in the ways below. The application
// does not read these parts, and the owner accepted them (ADR 0073):
//   - The module keeps the raw white space, and ignores the newlines of <br> and <p>, in
//     p-* and e-* values and in the implied name ("Jane\n   Doe", not "Jane Doe").
//   - The implied name can differ: for an <img alt="bee">, then the text "n" and a <br>,
//     mf2py gives "bee n" and the module "been". For an empty name, mf2py gives [""] and
//     the module no "name". For an <img alt="">, the implied name of mf2py skips it, and
//     the module gives no name.
//   - A nested h-* value of a property has no "children" and no empty "value". A
//     backcompat item loses its "id".
//   - An absolute URL is written again: "https://A.example/a/../b" becomes
//     "https://A.example/b".
//   - The key "debug", and an empty "text" of rel-urls, are missing.
//
// It returns an error when the output of the module does not encode as JSON.
//
// TODO(port): after parity, remove this layer and use the output of the module, which
// follows the current spec, as the owner asked in the review of #127. The readers of the
// output (webmentions, facepile, lookup) must then accept it, and the rows of
// webmention.source_microformats that have the mf2py form need a one-time conversion, or
// readers that accept both forms.
func Parse(doc *html.Node, base *url.URL) (map[string]any, error) {
	parsed, err := json.Marshal(mf2.ParseNode(doc, base))
	if err != nil {
		return nil, fmt.Errorf("encode the microformats: %w", err)
	}
	var data map[string]any
	if err := json.Unmarshal(parsed, &data); err != nil {
		return nil, fmt.Errorf("decode the microformats: %w", err)
	}

	dateTimeNames := dateTimeProperties(doc)
	items, _ := data["items"].([]any)
	for _, item := range items {
		toMf2py(item, dateTimeNames)
	}
	if alternates := alternates(doc, base); len(alternates) > 0 {
		data["alternates"] = alternates
	}
	return data, nil
}

// backcompatDateTimes maps the classes of microformats1 that mf2py reads as a dt-*
// property to the name of that property. It comes from the rules in the
// backcompat-rules directory of mf2py 1.1.3.
var backcompatDateTimes = map[string]string{
	"published":  "published",
	"updated":    "updated",
	"duration":   "duration",
	"dtreviewed": "reviewed",
	"bday":       "bday",
	"dtend":      "end",
	"dtstart":    "start",
}

// dateTimeProperties returns the names of the dt-* properties in doc.
//
// TODO(port): the module does not tell which properties come from a dt-* class, so a
// property name that doc also uses with p-*, u-* or e-* is normalized there too. mf2py
// normalizes only the dt-* value.
func dateTimeProperties(doc *html.Node) map[string]bool {
	names := map[string]bool{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		for _, class := range strings.Fields(attr(n, "class")) {
			if name, ok := strings.CutPrefix(class, "dt-"); ok {
				names[name] = true
			} else if name, ok := backcompatDateTimes[class]; ok {
				names[name] = true
			}
		}
	}
	return names
}

// toMf2py changes item, a microformat of the module in its JSON form, and its nested
// microformats to the form of mf2py.
func toMf2py(item any, dateTimeNames map[string]bool) {
	m, ok := item.(map[string]any)
	if !ok {
		return
	}
	properties, _ := m["properties"].(map[string]any)
	for name, values := range properties {
		values, _ := values.([]any)
		for i, value := range values {
			switch value := value.(type) {
			case string:
				if dateTimeNames[name] {
					values[i] = normalizeDateTime(value)
				}
			case map[string]any:
				// A photo with an alt text has no "type". mf2py 1.1.3 gives its URL only,
				// because the original does not set its option img_with_alt.
				if _, isItem := value["type"]; !isItem {
					if _, hasAlt := value["alt"]; hasAlt {
						values[i] = value["value"]
					}
					continue
				}
				toMf2py(value, dateTimeNames)
			}
		}
	}
	children, _ := m["children"].([]any)
	for _, child := range children {
		toMf2py(child, dateTimeNames)
	}
}

// dateTimeRegex is DATETIME_RE of mf2py, the form of a full date and time. Python's \d is
// \p{Nd} (rulebook §4).
var dateTimeRegex = regexp.MustCompile(
	`^(?P<date>(\p{Nd}{4}-\p{Nd}{2}-\p{Nd}{2})|(\p{Nd}{4}-\p{Nd}{3}))(?P<separator>[T ])` +
		`(?P<time>(?P<rawtime>(?P<hour>\p{Nd}{1,2})` +
		`(:(?P<minute>\p{Nd}{2})(:(?P<second>\p{Nd}{2})(\.\p{Nd}+)?)?)?)` +
		`( ?(?P<ampm>am|pm|a\.m\.|p\.m\.|AM|PM|A\.M\.|P\.M\.))?` +
		`( ?(?P<tz>Z|[+-]\p{Nd}{1,2}:?\p{Nd}{2}?))?)$`)

// normalizeDateTime is normalize_datetime of mf2py. It returns value with a 24-hour time
// and a calendar date, when value is a full date and time. It returns any other value as
// it is.
func normalizeDateTime(value string) string {
	match := dateTimeRegex.FindStringSubmatch(value)
	if match == nil {
		return value
	}
	group := func(name string) string { return match[dateTimeRegex.SubexpIndex(name)] }

	date := group("date")
	// A date of the form YYYY-DDD is the day of the year. strptime("%Y-%j") of Python
	// accepts 1 to 3 digits for the day, and the regular expression gives 3.
	if t, err := time.Parse("2006-002", date); err == nil {
		date = t.Format("2006-01-02")
	}

	hour := group("hour")
	if ampm := group("ampm"); ampm != "" {
		// The regular expression gives 1 or 2 digits, so Atoi does not fail.
		h, _ := strconv.Atoi(hour)
		switch {
		case (ampm[0] == 'a' || ampm[0] == 'A') && h == 12:
			hour = "00"
		case (ampm[0] == 'p' || ampm[0] == 'P') && h < 12:
			hour = strconv.Itoa(h + 12)
		}
	}
	minute := group("minute")
	if minute == "" {
		minute = "00"
	}

	result := date + group("separator") + hour + ":" + minute
	if second := group("second"); second != "" {
		result += ":" + second
	}
	return result + group("tz")
}

// alternates returns the "alternates" of mf2py: for each <a>, <area> and <link> element
// of doc with the rel "alternate", in the order of doc, its URL resolved against base, its
// other rels, its text, and its attributes media, hreflang, type and title.
func alternates(doc *html.Node, base *url.URL) []any {
	var result []any
	for n := range doc.Descendants() {
		isLink := slices.Contains([]atom.Atom{atom.A, atom.Area, atom.Link}, n.DataAtom)
		if n.Type != html.ElementNode || !isLink {
			continue
		}
		rels := strings.Fields(attr(n, "rel"))
		if !slices.Contains(rels, "alternate") {
			continue
		}
		alternate := map[string]any{"url": resolve(base, attr(n, "href"))}
		var otherRels []string
		for _, rel := range rels {
			if rel != "alternate" {
				otherRels = append(otherRels, rel)
			}
		}
		if len(otherRels) > 0 {
			alternate["rel"] = strings.Join(otherRels, " ")
		}
		alternate["text"] = strings.TrimSpace(textContent(n))
		for _, name := range []string{"media", "hreflang", "type", "title"} {
			if value, ok := attrOK(n, name); ok {
				alternate[name] = value
			}
		}
		result = append(result, alternate)
	}
	return result
}

// resolve is try_urljoin of mf2py: it returns ref resolved against base. It returns ref as
// it is when base is nil, when ref starts with "http://" or "https://", and when ref does
// not parse.
func resolve(base *url.URL, ref string) string {
	if base == nil || strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(u).String()
}

// textContent returns the text of n and of all its descendants, as get_text of bs4.
func textContent(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

// attr returns the value of the attribute name of n, or "" when n does not have it.
func attr(n *html.Node, name string) string {
	value, _ := attrOK(n, name)
	return value
}

// attrOK returns the value of the attribute name of n, and whether n has it.
func attrOK(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// PORT STATUS: confidence=medium todos=2
