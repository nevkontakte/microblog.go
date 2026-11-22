# Replace pyLower with strings.ToLower

Status: open, for after parity. Asked by the owner in the review of amendment 5
([#40](https://github.com/nevkontakte/microblog.go/pull/40)).

Amendment 5 adds `pyLower` (`internal/text`), which reproduces Python's `str.lower()`. The
port uses it where lower-cased text reaches output, for example the hashtag URLs that
`app/source.py` builds.

`pyLower` and Go's `strings.ToLower` differ only for a few characters, such as U+0130 and
a word-final capital sigma. After parity, replace `pyLower` with `strings.ToLower` and
delete it, for simplicity. A hashtag that contains such a character then gets another URL
than the original gives it.
