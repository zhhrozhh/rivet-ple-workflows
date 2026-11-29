---
name: intake-review
tags: [intake, verification, source-review]
---

## Description

Independently audit the complete intake draft against the original instruction and participant-visible source material. Hand off a corrected intake.json for the solver.

## Procedure

0. Read the draft at the supplied path, in chunks if necessary. Read the original instruction and first-read documents. Independently enumerate the task input roots and compare paths in both directions. Record discrepancies in scratch. Keep review work outside the submission directory.
1. Reopen the sources. For every catalog entry verify its summary, importance, use, revision, role and evidence locator. Batch deterministic reads: count dataset records and unique keys, inspect workbook sheets and headers, distinguish populated drawing layers from definitions, inspect model entity IDs, and check document clauses. Verify which properties each source governs. Downgrade unsupported claims, mark inaccessible material and resolve conflicts where the source settles them.
2. Trace governing clauses to constraints and deliverable checks. Check units, exceptions, aggregation, tolerances, business keys, time/budget milestones, and dependencies that require recalculation after a design change. Distinguish explicit requirements from derived checks. Preserve verified details. Cross-check each consequential correction against the source and put a concise change summary with locators (or confirmation if unchanged) in notes. Keep residual uncertainties in open_issues.
3. [final] Call save_intake with the complete reviewed report including the corrected file catalog and task plan. Resolve validation errors and call workflow_finish after a successful save.

## Rule

- 0 -> 1
- 1 -> 2
- 2 -> 3

## Appendix

Use the same intake schema as the draft. Review only participant-visible inputs accessible through the task tools. Treat the draft as a set of claims, and keep source citations tied to the properties they support. This stage ends with the reviewed handoff.
