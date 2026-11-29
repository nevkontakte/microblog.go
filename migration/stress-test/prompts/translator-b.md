# Translator B (stress test: native baseline)

Port the Python file `DIR/FILE` to Go the way a fluent Go engineer would write it
natively. Write the result as `DIR/OUT`, and run `gofmt -w` on it.

Work only inside `DIR`: read nothing outside it, and don't search the file system. The
file uses other modules of its application that aren't in `DIR`; call them with natural
Go names and write no stubs for them. Don't run git.

Reply with only: lines written.
