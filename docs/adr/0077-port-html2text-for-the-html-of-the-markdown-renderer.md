# 77. Port html2text for the HTML of the Markdown renderer

Date: 2026-12-28

## Status

Accepted

## Context

Rulebook §1 tells the port to write html2text by hand. The templates give it only the HTML
of the Markdown renderer of the application: the content and the summary of a local post,
and the summary of the local actor.

The first port of html2text copied each edge case of the Python implementation: the pieces
in which `HTMLParser` gives text, its defects with `&#`, the wrap of `textwrap` after the
hyphen of a word. It was 912 lines, and most of them served inputs that the application
never gives to it.

In the review of #137, the owner decided that this port does not have to emulate edge
cases of the Python implementation where no specification requires them. The owner makes
such a decision for each port, from the cost of the complexity and of the maintenance and
from the value of the compatibility. It is not a general rule.

## Decision

`internal/html2text` gives the same text as html2text 2020.1.16 for the HTML of the
Markdown renderer. For other HTML, it is as simple and Go-native as possible:

- It parses with the HTML parser of `golang.org/x/net/html`, so broken markup and
  character references follow HTML5.
- It does not copy a defect or an accident of the Python implementation.
- The package comment lists the known differences. A test case shows each one.

The other ports of libraries keep the rules of the rulebook. The owner can decide another
such case in the review of a port.

## Consequences

- The port is shorter and easier to read and to change: 539 lines in place of 912.
- On uncommon input, the text can differ from the original, for example "©" in place of
  "(C)". The package comment names each known difference.
