# Go style guide

This guide applies to all Go code in this repository: translations, tests, tools and
fixes. `CLAUDE.md` imports it, so every session and every subagent has it. When a rule
here and a habit disagree, the rule is correct.

**Keep this guide complete.** When the owner gives style guidance in a review (often
marked `STYLE GUIDANCE:`), add it to this file in the same PR that applies it. Then apply
it to all open PRs. Guidance that is not in this file is lost to the next session.

## 1. Errors

**1.1. Handle every error.** Do not discard an error with `_` unless a comment says why.

**1.2. Return an error. Panic only for a failure that "never" happens.**

- Return an error for a failure that can occur in normal execution. What is normal depends
  on the context: it is a failure that is likely to occur. Examples are input from a user
  or from the network, a file that does not exist, and a request that fails. A faulty CPU
  is not normal, unless the program runs on so many machines that one is likely to have a
  fault.
- Also return an error for an unusual failure, by default. A panic is correct only when an
  error result makes the API hard to use for a failure that "never" occurs. Such a failure
  is usually a defect of the program. When the function already returns an error, return
  an error also for this failure.
- A panic is also correct when the program cannot continue at all. A panic is a crash, not
  an exception. It does not always stop the process: a panic in the handler of an HTTP
  request ends that request, and the server continues.

**1.3. Add context when you return an error.** The context names the operation that failed
and its subject: `fmt.Errorf("look up %s: %w", host, err)`. Name the function that failed,
not its caller. A bare `return err` is wrong.

Go errors have no stack trace, so the context is what tells a reader where an error came
from. For the same reason, two call sites never return the same text, also in one
function.

**1.4. Do not log an error that you return.** The caller decides what to do with it. A
Python `logger.exception(...)` followed by `raise` becomes a `return` with context, and no
log line.

**1.5. Do not make an error only to unwrap it.** When a caller branches on a value, such
as the status of a response, give it the value, and let it test the value. Make an error
where the code returns or reports a failure.

**1.6. Do not declare a variable only to test the type of an error.**

- To test only the type, write `errors.As(err, new(*T))`. This is an expression, so it can
  be a condition or a `case`.
- When the code uses the value, write `v, ok := errors.AsType[*T](err)` in the narrowest
  scope: `if v, ok := errors.AsType[*T](err); ok && v.Timeout() { … }`.
- Write a condition inline where only one test uses it. Do not give it a name first.

## 2. Names and placement

**2.1. Names are descriptive, unambiguous and short.** A reader understands what a
function does from its name. Do not use a word with another common meaning in the same
code, for example "template" for a copy of a database.

**2.2. Do not repeat the package name.** Write `key.FromDict`, not `key.KeyFromDict`.

**2.3. Put a function in the file where it belongs logically.**

**2.4. Do not add global state.** Pass a dependency as an argument. Global state that the
port keeps from the original gets a `TODO(port):` comment, for a change after parity.

**2.5. Write a query inline where only one call uses it.** Then the reader sees the SQL at
the call, and does not look for it. When several calls use one query, declare the query in
the narrowest scope that holds all of them: in the function, when they are in one
function. When a query takes more than one line, write it as one raw string (`` `...` ``),
not as a sum of strings. Give a value to a query as a parameter, also in a test (rule
5.2).

**2.6. Keep a part of a query and its arguments together.** When a branch adds a part to a
query, the same branch adds the arguments of that part. Do not choose the parts in one
place and the arguments in another place, because the two choices can drift apart.

- Make the control flow the same for all requests where you can. Example: without a
  cursor, a page uses a time after the time of each row (an "infinite future"). Then the
  query is the same with a cursor and without one.
- The `database` package accepts only constant query text (ADR 0044). So an optional
  filter is a condition on its argument in the constant text, as
  `(? = '' OR inbox.ap_type = ?)`.

## 3. Documentation and comments

**3.1. Each exported name has a godoc.** It says what the function is for, what it does,
and what each argument means. Name the special cases: empty input, not found, and the
errors that the caller can test with `errors.As` or `errors.Is`. Be concise, but leave out
nothing that a caller needs.

**3.2. Document what a value can be:** the format of a string, the types that an `any` can
hold, the unit or the dimension of a number. Document each struct field whose meaning is
not obvious. Describe all valid inputs, not only the ones that the current callers use.

**3.3. A comment says why, not what.** Do not repeat the code in words, and do not state
facts that every Go programmer knows.

**3.4. Put a comment next to the code that it explains.**

## 4. Control flow

**4.1. Write idiomatic Go control flow.**

- Return early. Handle the error or the special case first, and return. The main path
  stays at the left margin.
- Do not chain conditions to avoid a return. Write `if err != nil { return … }`, not
  `if err == nil && x { … }`.
- Use a `switch` for a chain of three or more conditions on one value.

**4.2. Declare a variable close to its first use.** Do not declare all variables at the
top of a function.

**4.3. Write a string literal with many `"` characters as a raw string** (`` `...` ``), so
that it needs no escapes. Add a final newline with `+ "\n"`.

**4.4. Use high-level tools for concurrency,** such as `errgroup` and `sync.WaitGroup`,
not channels, counters or locks that you manage yourself. When a low-level tool is
necessary, a comment says why.

## 5. Libraries

**5.1. Use the standard library first.** Before you write a helper, look for a function in
the standard library, or in a module that the project already uses, that does the same,
even if it is not an exact match. When you write the helper anyway, explain to the owner
why the library function does not fit, so that the owner can decide.

**5.2. Do not write HTML or SQL by hand.** Custom escaping causes XSS and SQL injection.
Use `html.Render`, `html/template` and query parameters.

## 6. Types and API shape

**6.1. Use a type for a value with a meaning:** `time.Duration`, not an `int` of seconds,
and `time.January`, not `"January"`.

- Keep a time as a `time.Time` and a duration as a `time.Duration`. Calculate with their
  methods. Convert to a number only where you serialize the value.
- A value from a small fixed set is an enum type.

**6.2. Put an operation on a type as its method.** Example: a `Config` method that returns
a `time.Duration`, so that each caller does not convert.

**6.3. A Python constructor becomes a function that returns the type:**
`func FromDict(data map[string]any) (*Key, error)`.

**6.4. Take a pointer only for a reason:** the function changes the value, or the value is
large. Take a `string`, a slice or a small struct by value.

**6.5. A package returns its own types.** A function returns a type that the package
defines or that the standard library defines, not a type that the caller must unwrap with
knowledge of the implementation. Return a typed result, not a raw map that each caller
parses again.

## 7. Tests

**7.1. A failure message says what the test wants and what it got,** in this order, and
names the function under test:
`t.Errorf("want: text.Slugify(%q) returns %q; got: %q", in, want, got)`.

**7.2. Compare full strings and structs with `cmp.Diff`.** The call is
`cmp.Diff(want, got)`, and the message has the form
`"text.Slugify(%q) returned diff (-want,+got):\n%s"`.

**7.3. Do not write a bare `t.Fatal(err)`.** Say which call failed.

**7.4. Report a failure through `t`, never with a panic.** A helper that can fail takes a
`testing.TB` and calls `t.Helper()`. It calls `t.Fatalf` when the rest of the test cannot
continue, and `t.Errorf` when it can.

**7.5. Declare the table of a table-driven test before the loop,** also when it is small:
`tests := []struct{…}{…}`, then `for _, tt := range tests`. Run each case as a subtest
with `t.Run`.

**7.6. A test checks what its name says.** Do not test a library that the code uses. Do
not keep a test whose only purpose was a one-time check.

**7.7. Do not assume that code finishes in a fixed time.** CI is busy. Wait for a
condition, not for a duration.

**7.8. Leave nothing behind.** Use `t.TempDir()` and `t.Cleanup`. Two tests never share a
directory.

**7.9. Check the error apart from the result.** Test `err` first, with its own message.
Call `t.Fatalf` when the result cannot be used. Then compare the result, a struct or a
slice with `cmp.Diff` (rule 7.2).

**7.10. Subtests share no state.** Make each fixture that has state, such as a test
server, in the subtest that uses it, or reset its state at the start of the subtest.
Shared state makes a result depend on the order of the subtests.

**7.11. Tests share no state.** Make each fixture that has state, such as a server, a
proxy or an environment variable, in the test that uses it, and remove it in `t.Cleanup`.
Do not make a fixture in `TestMain` or keep it in a package variable.

**7.12. Put a reusable fixture in a test package,** not in one test file:
`internal/testserver` for HTTP servers and proxies, `internal/database/testdb` for
databases. A test never defines a table of the original. It uses the schema that
`testdb.Open` makes. Only the tests of `internal/database` define their own tables, to
test the access layer apart from the schema.

**7.13. Test logic, not lookups.** Do not write a test for a function that only reads a
field or a key. Do not add a case that takes the same path through the code as another
case. A test that adds no information makes the code harder to change.

**7.14. Give a fixture a name that says what it is,** as `remoteActorID`. Do not copy a
placeholder name from the original, such as `toto`.

**7.15. Write the tests of a function in the PR that adds it,** also when a path calls a
function that is not translated yet. Start such a test with `t.Skip` and a `TODO(port):`
message that names the missing function. Then the PR shows what its tests cover, and the
test fails nothing until the function is translated.

## 8. Documents

**8.1. Write prose in ASD-STE100:** reports, ADRs, the rulebook and PR descriptions. Do
not use terms that you invented. Give the owner the context for each decision. Leave out
details that the decision does not need.

**8.2. Format Markdown with prettier.**
