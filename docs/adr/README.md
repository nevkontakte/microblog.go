# Architecture decision records

Decision ledger for microblog.go, in [Michael Nygard's format](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions).
How the ledger works is itself a decision: see [0001](0001-record-architecture-decisions.md).
To add one, copy [template.md](template.md) to the next number and add it to this list.

| # | Decision | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted, amended by [0053](0053-amend-an-accepted-record-in-part.md) |
| [0002](0002-follow-the-migration-kit-process.md) | Follow the migration kit process | Accepted |
| [0003](0003-keep-wire-and-disk-compatibility.md) | Keep wire and on-disk compatibility with microblog.pub | Accepted |
| [0004](0004-drop-python-customization-hooks.md) | Drop Python customization hooks | Accepted |
| [0005](0005-embed-templates-with-wholesale-override.md) | Embed templates with a wholesale on-disk override | Accepted |
| [0006](0006-review-every-unit-as-a-pull-request.md) | Review every unit of work as a pull request | Accepted |
| [0007](0007-use-the-gate-0-model-plan.md) | Use the gate-0 model plan | Accepted |
| [0008](0008-license-under-agpl-3.0.md) | License the port under AGPL-3.0 | Accepted |
| [0009](0009-translate-one-to-one-before-refactoring.md) | Translate one-to-one before refactoring | Accepted |
| [0010](0010-judge-federation-with-paired-instances.md) | Judge federation with paired instances | Accepted |
| [0011](0011-replace-scss-with-plain-css.md) | Replace SCSS with plain CSS | Accepted |
| [0012](0012-write-code-for-human-readers.md) | Write code for human readers | Accepted |
| [0013](0013-run-the-judge-as-a-program.md) | Run the judge as a program | Accepted |
| [0014](0014-record-the-mastodon-replay-set-from-a-real-server.md) | Record the Mastodon replay set from a real server | Accepted |
| [0015](0015-use-json-gold-for-ld-signatures.md) | Use json-gold for LD signatures | Accepted |
| [0016](0016-define-the-port-scope-and-layout.md) | Define the port's scope and package layout | Accepted |
| [0017](0017-access-sqlite-through-database-sql.md) | Access SQLite through database/sql | Superseded by [0044](0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md) |
| [0018](0018-serve-http-with-the-standard-library.md) | Serve HTTP with the standard library | Accepted |
| [0019](0019-run-the-server-and-the-workers-in-one-process.md) | Run the server and the workers in one process | Accepted, amended by [0054](0054-stop-the-server-on-sighup.md) and [0055](0055-restart-a-worker-whose-loop-fails.md) |
| [0020](0020-adopt-the-go-dependency-set.md) | Adopt the Go dependency set | Accepted |
| [0021](0021-render-markdown-with-goldmark.md) | Render Markdown with goldmark | Superseded by [0041](0041-render-markdown-with-the-default-goldmark-renderer.md) |
| [0022](0022-allow-lossy-image-re-encodes-to-differ.md) | Allow lossy image re-encodes to differ | Accepted |
| [0023](0023-store-go-error-text-instead-of-tracebacks.md) | Store Go error text instead of tracebacks | Accepted |
| [0024](0024-tolerate-unicode-version-differences.md) | Tolerate Unicode version differences | Accepted |
| [0025](0025-let-each-layer-check-its-own-input.md) | Let each layer check its own input | Accepted |
| [0026](0026-render-code-of-an-unknown-language-as-plain-text.md) | Render code of an unknown language as plain text | Accepted |
| [0027](0027-keep-go-default-content-encodings.md) | Keep Go's default content encodings | Accepted |
| [0028](0028-put-the-http-client-in-its-own-package.md) | Put the HTTP client in its own package | Accepted |
| [0029](0029-log-values-with-go-formatting.md) | Log values with Go formatting | Accepted |
| [0030](0030-use-the-standard-library-for-urls-base64-and-templates.md) | Use the standard library for URLs, base64 and templates | Accepted |
| [0031](0031-apply-the-image-threshold-to-proxy-thumbnails.md) | Apply the image threshold to proxy thumbnails | Accepted |
| [0032](0032-translate-in-strict-dependency-order.md) | Translate in strict dependency order | Superseded by [0036](0036-translate-in-batches-of-packages.md) |
| [0033](0033-put-the-server-error-in-its-own-package.md) | Put the server error in its own package | Accepted |
| [0034](0034-use-the-standard-library-for-remote-input.md) | Use the standard library for remote input | Accepted |
| [0035](0035-tolerate-another-encoding-of-json.md) | Tolerate another encoding of JSON | Accepted |
| [0036](0036-translate-in-batches-of-packages.md) | Translate in batches of packages | Accepted, amended by [0047](0047-write-unit-tests-for-each-package-in-its-batch.md) |
| [0037](0037-test-library-ports-against-probes-of-the-original.md) | Test library ports against probes of the original | Accepted |
| [0038](0038-tolerate-the-differences-of-the-batch-1-ports.md) | Tolerate the differences of the batch-1 ports | Accepted |
| [0039](0039-tolerate-the-differences-of-the-batch-2-ports.md) | Tolerate the differences of the batch-2 ports | Accepted |
| [0040](0040-decode-the-configuration-with-strict-toml-types.md) | Decode the configuration with strict TOML types | Accepted |
| [0041](0041-render-markdown-with-the-default-goldmark-renderer.md) | Render Markdown with the default goldmark renderer | Accepted |
| [0042](0042-write-html-with-html-render.md) | Write HTML with html.Render | Accepted |
| [0043](0043-highlight-code-with-the-styles-and-lexers-of-chroma.md) | Highlight code with the styles and lexers of chroma | Accepted |
| [0044](0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md) | Access SQLite through database/sql, with a transaction from the first write | Accepted, amended by [0059](0059-scan-each-query-with-its-own-column-list.md) |
| [0045](0045-name-the-lexer-of-a-code-block-with-chroma-aliases.md) | Name the lexer of a code block with chroma's aliases | Accepted |
| [0046](0046-skip-the-judge-for-documents-and-migration-records.md) | Skip the judge for documents and migration records | Accepted |
| [0047](0047-write-unit-tests-for-each-package-in-its-batch.md) | Write unit tests for each package in its batch | Accepted |
| [0048](0048-resolve-a-relative-url-as-rfc-3986-says.md) | Resolve a relative URL as RFC 3986 says | Accepted |
| [0049](0049-clean-up-each-batch-after-the-translation.md) | Clean up each batch after the translation | Accepted |
| [0050](0050-keep-the-go-style-guide-in-style-md.md) | Keep the Go style guide in STYLE.md | Accepted |
| [0051](0051-fix-the-defects-of-the-webfinger-lookup.md) | Fix the defects of the WebFinger lookup | Accepted |
| [0052](0052-return-a-typed-webfinger-document.md) | Return a typed WebFinger document | Accepted |
| [0053](0053-amend-an-accepted-record-in-part.md) | Amend an accepted record in part | Accepted |
| [0054](0054-stop-the-server-on-sighup.md) | Stop the server on SIGHUP | Accepted |
| [0055](0055-restart-a-worker-whose-loop-fails.md) | Restart a worker whose loop fails | Accepted |
| [0056](0056-end-each-wait-of-a-worker-on-a-cancel.md) | End each wait of a worker on a cancel | Accepted |
| [0057](0057-share-the-base-actor-properties-through-an-embedded-type.md) | Share the base actor properties through an embedded type | Accepted |
| [0058](0058-share-the-base-object-properties-through-an-embedded-type.md) | Share the base object properties through an embedded type | Accepted |
| [0059](0059-scan-each-query-with-its-own-column-list.md) | Scan each query with its own column list | Accepted |
| [0060](0060-skip-the-tags-and-attachments-that-are-not-objects.md) | Skip the tags and attachments that are not objects | Accepted |
| [0061](0061-give-each-test-the-full-schema-of-the-original.md) | Give each test the full schema of the original | Accepted |
| [0062](0062-verify-http-signatures-as-go-and-mastodon-do.md) | Verify HTTP signatures as Go and Mastodon do | Accepted |
| [0063](0063-find-urls-with-the-linkify-extension-of-goldmark.md) | Find URLs with the Linkify extension of goldmark | Accepted |
| [0064](0064-escape-the-code-of-a-code-block.md) | Escape the code of a code block | Accepted |
| [0065](0065-render-autolinks-with-the-renderer-of-goldmark.md) | Render autolinks with the renderer of goldmark | Accepted |
| [0066](0066-keep-the-final-dot-after-a-mention-as-text.md) | Keep the final dot after a mention as text | Accepted |
| [0067](0067-sort-the-mentioned-actors-by-id.md) | Sort the mentioned actors by ID | Accepted |
| [0068](0068-render-a-profile-text-with-markdownify.md) | Render a profile text with Markdownify | Accepted |
| [0069](0069-read-a-full-actor-with-one-function.md) | Read a full actor with one function | Accepted |
