# Translation, batch 19

Date: 2026-12-28. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
amended in this PR (§2, "Jinja2", and §4, "Order", by ADR 0076).

## What ran

- **Scope.** A design gate for the HTML pages, before `app/templates.py`. The owner chose
  this way in the session, from three options: this gate, `app/templates.py` alone with a
  `TODO(port)` loader, or one large batch with all the templates.
- **Why.** No batch of the plan translated the 24 Jinja templates of `app/templates/`
  (1,767 lines), and the rulebook did not say how Jinja's inheritance, macros and includes
  become `html/template`. The loader of `app/templates.py` (`Jinja2Templates`) depends on
  this mapping.
- **Decision**
  ([ADR 0076](../../../docs/adr/0076-compose-each-page-from-templates-with-typed-data.md)),
  the design that the owner gave in the review of #136: all templates in one set, the page
  template as the entry point, composition of the layout parts in place of inheritance,
  and a typed data struct for each template, with the logic in its methods. A macro is a
  `{{define}}` or a function that returns `template.HTML`.
- **Code.** `internal/templates/load.go`: `Load`, `Templates.Execute` and
  `Templates.Render`, with the tests in `load_test.go`. The tests use small templates: the
  parts of a layout, two pages that compose them with typed data, a helper method, and a
  macro as a function.
- **Rulebook.** §2, "Jinja2", has the rules to convert a template. §4, "Order", puts the
  templates after `app/templates.py`, in batches of their own, before `app/admin.py`.
- **Pipeline:** I wrote the code, the tests, the ADR and this report myself, on Opus, with
  no subagents.
- **Checks:** `go vet` and gofmt pass. `go test` is not allowed in this session, so I ran
  the cases of the tests as a program: each gives the expected result. CI runs the tests.

## Decisions

- **The design of ADR 0076.** My first version kept Jinja's inheritance, with one set for
  each page and a `map[string]any` as the data. The owner asked for the design above in
  the review, and this PR now has it.
- **`url_for`.** My first version gave the templates a function in the data. With typed
  data, a URL is a field or a method of the data type, so this question is closed.

## Plan of the next batches

- **Batch 20:** `app/templates.py` → `internal/templates/templates.go`: the filters, the
  globals, the data type of the layout (the shared variables of `render_template`) and
  `_clean_html`.
- **Batch 21 and later:** the 24 templates, in batches that the report of batch 20
  proposes. `layout.html`, `utils.html` and `header.html` come first.
- Then `app/admin.py` and the other routes.

## Burndown and next

- **Done:** 39 of 58 units (67%). This gate adds no unit of the manifest.
- **Cost:** $2.28 in 19 active minutes, with no subagents (line `3-batch19` of
  `migration/cost-log.tsv`). The review of batch 18 cost $11.86 in 47 active minutes (line
  `3-batch18-review`).
