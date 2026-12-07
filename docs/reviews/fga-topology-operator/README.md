# Review of the FGA Topology Operator design

These reports record the review of
[`docs/designs/fga-topology-operator.md`](../../designs/fga-topology-operator.md),
done on 2026-12-07.

The line numbers in each report refer to the document as it was when that
report was written. The document changed after each round of fixes, so later
line numbers no longer match earlier reports.

## Reports, in order

| Step | Report | What it covers |
| --- | --- | --- |
| Stage 5 | [zoom_out_report.md](zoom_out_report.md) | Scope and simplicity; trade-offs the design accepted without needing to |
| Stage 6 | [comprehension_report.md](comprehension_report.md) | Paraphrase by a reader with no context, and gaps in understanding |
| Stage 7 | [critic_report.md](critic_report.md) | Design, structure and style of the feature spec |
| Stage 8 | [intermediate_zoom_out_report.md](intermediate_zoom_out_report.md) | Scope, revisited after stages 6 and 7 |
| Stage 9 | [implementation_readiness_report.md](implementation_readiness_report.md) | Whether the implementation plan is ready to build (3 Blockers) |
| Summary | [consolidated_review_report.md](consolidated_review_report.md) | Findings from stages 5-9 merged into 28 actions, with a traceability matrix |
| Fixes 1 | [goldfish_review_report_round1.md](goldfish_review_report_round1.md) | Fixes for the 3 Blockers (13 edits) |
| Re-audit | [implementation_readiness_report_round2.md](implementation_readiness_report_round2.md) | Stage 9 again, on the reduced-scope document (1 Blocker) |
| Fixes 2 | [goldfish_review_report.md](goldfish_review_report.md) | Fixes for the re-audit findings (58 edits) |

## Outcome

- **Scope:** the author reduced the v1 scope:
  - `Retain` only;
  - namespaced `FGAServer` only;
  - no version probe;
  - every declared tuple is owned by its set;
  - no conditional tuples.

  The deferred items are listed under "Future Improvements" in the design.
- **Status:** the design was approved on 2026-12-07.
- **Not yet checked against source:** a few names in the second round of
  fixes. The list is in `goldfish_review_report.md`. Confirm them during
  implementation.
