---
title: Atlas agent guidance
content_type: instructions
tags: [kind/instructions]
---

# Atlas agent guidance

## User-owned decisions

- Add, set, reword or clear a personal todo only when the user explicitly asks. Use `atlas todo add`, `set` or `clear` for those changes.
- Mark an effort done only when the user explicitly asks. `atlas todo done <id>` clears its todo and records the completion date. Record deployment and acceptance only when separately evidenced.
- Change project status only when the user explicitly asks. Keep inferred next steps in prose as suggestions and preserve existing commitments.

## Records

- Projects use `projects/<id>/<Readable title>.md` with one `type: project` card per directory. Archived projects live under `projects/archive/`. Use `templates/project.md` when adding a project at the user's request.
- Efforts live under the owning project in `efforts/<slug>.md`. Use `templates/effort.md` for an effort without a personal todo. Keep dated evidence in the `## Log`, newest first.
- Use `library/` for cross-project notes. Give every note a readable `title`, a `type` or `content_type`, and a `kind/<kind>` tag. Include `project: <id>` and a `project/<id>` tag on project notes, and an `area/<section>` tag on library notes. Use `area/library` for files directly in `library/`.
- Read the owning record before editing and read back edited fields. Pass this vault's directory via `--root` so Atlas commands target it. From the vault root, validate with `atlas --root . check`. Use your editor's folder search to find records.

## Confidentiality and storage

Check source restrictions and the approved provider list before reading, searching, delegating or sharing restricted content. Apply the strictest source rule to any derivative. If approval is unclear, ask before handling the material.

```yaml
policies:
  client-restricted:
    projects: []
    allowed_providers: []
    shared_cloud_memory: false
  standard:
    allowed_providers: any
```

Use `policy: client-restricted` for restricted projects and populate the project IDs and approved providers above according to the owner's instructions. Standard records remain subject to the owner's source and workplace rules. Keep the vault local and seek explicit authorization before moving or publishing any content.
