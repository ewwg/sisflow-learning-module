# Course Transition Graph v1

Status: contract introduced; runtime execution and compiler migration are not part of CTG-01.

## Role

`Course Transition Graph v1` is the authoring-independent navigation contract inside a published Course Definition. Manual authoring, AI-assisted authoring, and import must produce the same graph format. Node and transition array order has no execution meaning.

The graph controls navigation only. It does not replace the SisFlow Content Contract v5.2/v5.3, the `Skill -> Concept -> Evidence -> Observations` hierarchy, mechanic evaluation, or mastery calculation.

## Shape

The standalone JSON Schema is `learning/schemas/course-transition-graph.schema.json`.

- `version`: exactly `1`.
- `entry`: ID of the initial unit node.
- `nodes`: unit nodes and explicit terminal nodes.
- `transitions`: directed edges, each requiring an action and a condition.

A `unit` node references an existing assembly unit through `unit_ref`. A `terminal` node has `terminal_state: "finished"` and no `unit_ref`.

V1 conditions are intentionally closed:

- `{ "type": "always" }`
- `{ "type": "evaluation", "outcome": "correct" | "incorrect" | "incomplete" }`

Arbitrary expressions, embedded code, and implicit conditions are not supported.

## Runtime action semantics

The runtime resolves these action IDs against the current unit node:

- `submit`: requires the matching evaluation outcome (`correct`, `incorrect`, or `incomplete`).
- `continue`: advances a non-exercise unit through an unconditional transition.
- `complete_course`: explicit unconditional course completion.
- `skip`: explicit learner-requested skip, resolved independently of submit outcomes.

A graph-bearing course must declare a `skip` transition for every unit where skipping
is allowed. The transition target is authored in the graph; runtime never infers a
sequential target. A missing matching transition is a routing error, not course
completion. A terminal node is the only graph-backed way to finish a course.

## Invariants

The Go model in `learning/coursegraph` validates:

- unique node and transition IDs;
- valid references for entry, from, and to;
- entry must be a unit node;
- unit nodes must reference a unit; terminal nodes must not;
- terminal nodes cannot have outgoing transitions;
- every unit node must have an explicit outgoing transition;
- at least one terminal node must exist and be reachable;
- all nodes must be reachable from entry;
- duplicate conditions for the same source/action are rejected;
- an `always` condition cannot coexist with other conditions for the same source/action.

Cycles are allowed, for remedial and retry flows. Array order is never a fallback route.

## CPS compatibility

`assembly.transition_graph` is optional during the introduction phase so existing CPS specs remain readable. When it is present:

- every `unit_ref` must resolve to an `assembly.unit_graph[].id`;
- every declared assembly unit must be represented exactly once;
- the graph entry's `unit_ref` must match `assembly.entry`;
- legacy `next`, `on_correct`, `on_wrong`, and `on_incomplete` fields must be empty. This prevents two competing navigation sources.

The old `unit_graph` remains the content-unit declaration during this phase. The new graph is the only navigation source for graph-bearing specs. Compiler and runtime execution migration will be delivered in later CTG steps.

## Example

```json
{
  "version": 1,
  "entry": "question-node",
  "nodes": [
    { "id": "question-node", "kind": "unit", "unit_ref": "question" },
    { "id": "remedial-node", "kind": "unit", "unit_ref": "remedial" },
    { "id": "course-finished", "kind": "terminal", "terminal_state": "finished" }
  ],
  "transitions": [
    {
      "id": "question-correct",
      "from": "question-node",
      "action": "submit",
      "condition": { "type": "evaluation", "outcome": "correct" },
      "to": "course-finished"
    },
    {
      "id": "question-incorrect",
      "from": "question-node",
      "action": "submit",
      "condition": { "type": "evaluation", "outcome": "incorrect" },
      "to": "remedial-node"
    },
    {
      "id": "remedial-complete",
      "from": "remedial-node",
      "action": "complete_course",
      "condition": { "type": "always" },
      "to": "course-finished"
    }
  ]
}
```
