---
name: task-planning
tags: [planning, dependencies, dispatch]
---

## Description

Compile the validated intake into a task graph that a scheduler can dispatch without a routing model.

## Procedure

0. Read the complete intake.json at the supplied path, including the original deliverables, constraints, file catalog and milestones. Identify independent chains and the earliest complete delivery. Determine which tasks consume the exact same intermediate; assign one producer.
1. Specify independently assignable work. Give each task a registered worker workflow, concrete goal, exact catalog source paths, immutable artifact input IDs, control-only predecessors, milestone, and required app server names. Keep independent analysis, parsing and verification branches separate when they can really overlap. Declare all shared app access (including reads). Filesystem scratch is private to each task. Put optional optimization after a first complete publication. Use fresh artifact IDs for revised outputs. Make recomputation explicit via a dependency on the changed design.
2. [final] Submit the whole graph with save_task_plan. Correct returned issues. Finish after a successful receipt. Planning ends before execution.

## Rule

- 0 -> 1
- 1 -> 2

## Appendix

Every output is a private file with a unique artifact ID, a basename, format and a contract describing the data/units/keys downstream needs. For app work use a receipt file identifying the affected record. Each check names an output and gives a method, independent basis and observable pass condition. A worker reports success only after committing its outputs and passing all checks. Make checking a report of known design failures distinct from requiring a flawless design.

Use after only for completion gates without an artifact transfer. Link each intake constraint using its zero-based JSON pointer (/constraints/0 etc.). On an output, delivers lists exact intake deliverable targets it publishes or verifies as included in a package. The baseline phase collectively delivers every target. Prefer one atomic publication task per package. In refinement use new private outputs and explicitly order any repeated publication. Assign apps from the supplied server list; all access to a named app is exclusive during a task. Treat original sources as read-only snapshots even when a target updates an existing document. Exchange generated files only through declared artifact IDs; each task writes in its assigned private output directory. Shared mutable filesystem writes are restricted to explicit deliverable publication. The tool derives depends_on, exclusive_locks and private output paths; omit these from the tool call.
