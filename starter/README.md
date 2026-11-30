---
title: Atlas starter
content_type: guide
tags: [kind/guide, atlas]
---

# Atlas starter

Atlas keeps project cards, efforts and notes in local Markdown. Use your editor's folder search and the CLI for validation, todos and the weekly overview.

## Initialize a vault

Extract the archive for your operating system and CPU architecture. Run these commands from the extraction folder. The destination must be a new directory with an existing parent. Atlas publishes the destination once all files are ready. An interruption before that point can leave a hidden `.atlas-init-*` staging folder beside it.

On macOS or Linux:

```sh
./atlas version
./atlas init ./my-vault
cd ./my-vault
../atlas --root . check
```

In Windows PowerShell:

```powershell
.\atlas.exe version
.\atlas.exe init .\my-vault
Set-Location .\my-vault
..\atlas.exe --root . check
```

Open the new folder in your editor. The initializer creates `.atlas`, `AGENTS.md`, empty `projects/` and `library/` directories, and project and effort templates under `templates/`.

- To add a project, copy `templates/project.md` to `projects/<id>/<Readable title>.md` and replace the placeholders, including the project ID in its tag and workspace. Dates use `YYYY-MM-DD`. The workspace points to the project directory by default. You can use another existing directory via a vault-relative or native absolute path. Keep the single quotes around a Windows path, for example `workspace: 'C:\Work\code'`.
- Copy `templates/effort.md` to `projects/<id>/efforts/<slug>.md` to record an effort. Follow `AGENTS.md` for user-owned todos, completion and provider policy.
- Use `atlas --root . check`, `atlas --root . projects`, `atlas --root . show <id>` or `atlas --root . week` from the vault. Use the extracted executable's path as in the examples, or put it on `PATH`. An explicit `--root <vault>` takes precedence over `ATLAS_ROOT` and current-directory discovery.

## Optional integrations

- QMD requires a vault-local `qmd-local` executable (`qmd-local.exe` on Windows) and `.qmd/index.yml` configured for this vault before using `atlas search` or `atlas index`. Use editor search as the default.
- To include T3 threads, use `atlas week --t3` where the local T3 database and `sqlite3` are available. Atlas matches threads by workspace directory.
- Use `atlas backup` if you later place the new vault in its own local Git repository and make an initial commit. It bundles that repository's full committed history.

## Build from the source checkout

Use a POSIX shell, `zip`, and a local Go toolchain meeting the version in `cli/go.mod`. The Go module cache must already contain the module dependencies. The packaging build runs offline.

```sh
./starter/build.sh darwin/arm64 linux/amd64 windows/amd64
```

Pass one or more explicit targets. The supported targets are Darwin, Linux and Windows, each on `amd64` or `arm64`. `starter/VERSION` sets the reported CLI and archive version. Archives are written to `dist/atlas-starter/v<version>/`.

The script builds from a fixed list of CLI sources and embedded starter templates. Each archive contains the executable, this guide and third-party notices. The build stages and archive entries can be reviewed in `starter/build.sh`.
