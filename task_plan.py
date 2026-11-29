"""Compile a validated task graph; ready_batch is a pure dispatch policy."""
from pathlib import PurePosixPath


def compile_tasks(plan, intake, directory, workers, apps):
    rows = plan["tasks"]
    tasks = {t["id"]: t for t in rows}
    if len(tasks) != len(rows):
        raise ValueError("duplicate task id")
    sources = {f["path"] for f in intake["file_catalog"]["files"]}
    requirements = {f"/constraints/{i}" for i in range(len(intake["constraints"]))}
    targets = {d["target"] for d in intake["deliverables"]}
    baseline = {}
    publishers = {}
    covered = set()
    owners = {}
    for t in rows:
        tid = t["id"]
        if t["worker"] not in workers:
            raise ValueError(f"{tid}: unknown worker {t['worker']}")
        for field, allowed in (("sources", sources), ("requirements", requirements),
                               ("apps", apps), ("after", tasks)):
            unknown = set(t[field]).difference(allowed)
            if unknown:
                raise ValueError(f"{tid}.{field}: unknown {sorted(unknown)}")
        covered.update(t["requirements"])
        filenames = set()
        output_ids = set()
        locks = {"app:" + server for server in t["apps"]}
        for o in t["outputs"]:
            aid, filename = o["id"], o["filename"]
            if aid in owners:
                raise ValueError(f"{tid}: duplicate artifact {aid}")
            if (filename in ("", ".", "..") or PurePosixPath(filename).name != filename
                    or "\x00" in filename or filename in filenames):
                raise ValueError(f"{tid}: invalid or duplicate output basename {filename!r}")
            owners[aid] = tid
            output_ids.add(aid)
            filenames.add(filename)
            o["path"] = str(directory / "tasks" / tid / filename)
            for target in o["delivers"]:
                if target not in targets:
                    raise ValueError(f"{tid}: unknown deliverable {target}")
                publishers.setdefault(target, set()).add(tid)
                if t["milestone"] == "baseline":
                    if target in baseline:
                        raise ValueError(f"{tid}: duplicate baseline delivery {target}")
                    baseline[target] = tid
                # Targets may name the same package/member in different ways.
                locks.add("publication")
        checked = {c["output"] for c in t["checks"]}
        if checked != output_ids:
            raise ValueError(f"{tid}: checks must cover exactly its outputs: {sorted(output_ids)}")
        t["exclusive_locks"] = sorted(locks)
    if targets - baseline.keys():
        raise ValueError(f"missing baseline delivery: {sorted(targets - baseline.keys())}")
    if requirements - covered:
        raise ValueError(f"unassigned intake constraints: {sorted(requirements - covered)}")
    for t in rows:
        unknown = set(t["inputs"]) - owners.keys()
        if unknown:
            raise ValueError(f"{t['id']}: unknown input artifacts {sorted(unknown)}")
        parents = set(t["after"]) | {owners[a] for a in t["inputs"]}
        if t["milestone"] == "refinement":
            parents.update(baseline.values())
        elif any(tasks[p]["milestone"] != "baseline" for p in parents):
            raise ValueError(f"{t['id']}: baseline depends on refinement")
        t["depends_on"] = sorted(parents)
    # Transitive predecessors also distinguish ordered revisions from two
    # unordered writers racing to become the final published deliverable.
    ancestors = {}
    while len(ancestors) < len(rows):
        ready = [t for t in rows if t["id"] not in ancestors and
                 all(p in ancestors for p in t["depends_on"])]
        if not ready:
            raise ValueError(f"dependency cycle involving {sorted(tasks.keys() - ancestors.keys())}")
        for t in ready:
            parents = t["depends_on"]
            ancestors[t["id"]] = set(parents).union(*(ancestors[p] for p in parents))
    for target, ids in publishers.items():
        for i in ids:
            unordered = ids - ancestors[i] - {i} - {j for j in ids if i in ancestors[j]}
            if unordered:
                raise ValueError(f"unordered publishers for {target}: {i}, {sorted(unordered)}")
    return plan


def ready_batch(plan, states, max_parallel):
    """Return new task IDs for one scheduler snapshot. Absent state is pending.

    The caller atomically reserves this batch before polling again. Success
    means outputs are committed and checks passed for the current attempt.
    """
    tasks = plan["tasks"]
    active = [t for t in tasks if states.get(t["id"]) == "running"]
    slots = max_parallel - len(active)
    locks = {lock for t in active for lock in t["exclusive_locks"]}
    selected = []
    for t in sorted(tasks, key=lambda t: (t["milestone"] != "baseline", t["id"])):
        if len(selected) >= slots:
            break
        if states.get(t["id"], "pending") != "pending":
            continue
        if all(states.get(p) == "succeeded" for p in t["depends_on"]) and locks.isdisjoint(t["exclusive_locks"]):
            selected.append(t["id"])
            locks.update(t["exclusive_locks"])
    return selected
