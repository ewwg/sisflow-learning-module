# CTG-03 — Read-only Course Transition Graph Viewer

## Scope

Adds a read-only graph view for the existing Course Transition Graph v1 JSON contract.
The page is available at `/course-graph` and from the main sidebar as **Граф курса**.

## Use

1. Open `/course-graph`.
2. Paste a Transition Graph v1 JSON document into the source panel, or use **Загрузить JSON**.
3. Select **Показать граф**.
4. Inspect unit nodes, the entry node, terminal state, and directed transitions. Each edge displays its action and condition.

The initial example is illustrative only. It is not loaded from a published course.

## Boundaries

- This slice does not edit nodes or edges in the canvas.
- It does not persist graph changes or affect Course Runtime.
- The current frontend archive has no Course Builder / Authoring UI and no endpoint for retrieving a course's transition graph. Therefore the viewer accepts a graph document directly rather than pretending to load live course data.
- The viewer performs basic client-side JSON, node-reference, action, and condition checks for display. The Go `coursegraph.Validate` implementation remains authoritative for full contract validation.
