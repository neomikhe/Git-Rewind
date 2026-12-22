# git-rewind

**Undo Git mistakes — with an automatic backup, and the exact commands shown before anything runs.**

[![CI](https://github.com/neomikhe/git-rewind/actions/workflows/ci.yml/badge.svg)](https://github.com/neomikhe/git-rewind/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/neomikhe/git-rewind.svg)](https://pkg.go.dev/github.com/neomikhe/git-rewind)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

You ran `git reset --hard`. Or you amended the wrong commit, deleted a branch that still had
work on it, or finished a rebase and watched an afternoon disappear.

If it was committed, your work is almost certainly still there. Git keeps it — in the reflog,
in unreachable objects — but getting it back means reading `HEAD@{3}`, decoding `git fsck --lost-found`,
and typing another `reset --hard` while already rattled. That is a bad moment to be
improvising with a destructive command.

`git-rewind` reads that state for you, explains it in plain language, and offers the rescue
as a preview you approve.

---

## The ten-second rescue

![git rewind showing, then applying, the rescue for a commit lost to git reset --hard](.github/demo.gif)

```console
$ git reset --hard HEAD~1        # ...and there goes the whole afternoon

$ git rewind last
Rescue: Recover commits discarded by reset --hard

Will run:
  git reset --hard 934d4e82924dd15261bc6d74c5bff45024a0dc6d

  Moves your branch back to the recovered commit, replacing the current state (which is
  saved to the backup branch first). Any uncommitted changes are discarded.

Dry run. Re-run with --yes to apply it; a backup branch is always created first.

$ git rewind last --yes
Rescue: Recover commits discarded by reset --hard

Will run:
  git reset --hard 934d4e82924dd15261bc6d74c5bff45024a0dc6d

Done. The previous state is saved on branch backup/rewind-20260817-164646.
```

Nothing ran until you asked for it, you saw the exact command first, and the state you were
in before the rescue is still on a branch in case the rescue itself was the mistake.

## The interactive timeline

Run `git rewind` with no arguments and you get a navigable history of what actually happened
to the repository, with a risk level on every event:

```
git-rewind timeline (3 events)

> HEAD@{0}      2m  [red]    945a801  Reset the branch to HEAD~1 (1 commit left unreachable, recoverable)
  HEAD@{1}      5m  [green]  e205c73  Committed "second commit"
  HEAD@{2}      6m  [green]  945a801  Made the first commit "first commit"

up/down, j/k: move  |  enter: details  |  q, esc: quit  |  ?: help
```

Red, yellow and green are colours in your terminal too — but the label is always there, so
the risk is readable without them.

Press `enter` on an event to see what it did and what it left behind:

```
Event HEAD@{0}

  When     2026-08-17 16:44:00 UTC (2m ago)
  Kind     reset
  Risk     red
  Commit   945a801
  Who      Ada Lovelace
  What     Reset the branch to HEAD~1 (1 commit left unreachable, recoverable)
  Reflog   reset: moving to HEAD~1

  Commits left unreachable but still recoverable
    e205c73

enter: rescues  |  esc: back  |  q: quit  |  ?: help
```

Press `enter` again for the rescues that apply, and once more for the confirmation panel —
the real commands, one explanation per line, and every warning the rescue carries:

```
Rescue: Recover commits discarded by reset --hard

Will run:
  git reset --hard e205c733abdb3eac0c074db65389c8717ff69f45
      move the branch back onto the recovered commit e205c73

  Your current state is saved to a backup branch before anything runs.

  Moves your branch back to the recovered commit, replacing the current state (which is
  saved to the backup branch first). Any uncommitted changes are discarded.

y: apply  |  esc: back  |  q: quit  |  ?: help
```

`?` opens a help screen for whichever screen you are on, listing the keys it uses. On a very
large repository the timeline loads the most recent events first and offers `m` to load older
ones.

## What state am I actually in?

When you are not sure anything is wrong, `git rewind explain` says so in four lines:

```console
$ git rewind explain
Repository state

  HEAD          on branch main at 9665e14
  Working tree  1 uncommitted change — a backup branch does not preserve these
  Last event    just now  Reset the branch to HEAD~1 (1 commit left unreachable, recoverable)
  Unreachable   1 commit no branch or tag reaches, still recoverable

Something can be undone: Recover commits discarded by reset --hard
  "git rewind" reviews it interactively; "git rewind last" prints the exact commands.
  "git rewind find <text>" searches the unreachable commits for lost work.
```

## Finding work you cannot even name

Sometimes you do not know *which* commit you lost — only that it had a function in it. `git
rewind find` searches every commit no branch or tag reaches, through both commit messages and
the file contents at that commit:

```console
$ git rewind find "parseInvoiceTotal"
Matches for "parseInvoiceTotal": 1 commit, out of 1 commit no branch or tag reaches.

  3afd6f3  2026-08-14 16:02  Ada Lovelace  "add the invoice parser I spent all afternoon on"
      billing.go:3  func parseInvoiceTotal(raw string) (int, error) {
      keep it with: git branch rescued/3afd6f3 3afd6f35362bccb63bd89457fdd133230e72f0f9

That command only adds a branch pointing at the commit; nothing else changes.
```

The query is matched literally, so `parseInvoiceTotal()` searches for that text rather than
being read as a regular expression. `--messages` restricts the search to commit messages,
which is faster on very large repositories.

## Install

```bash
go install github.com/neomikhe/git-rewind/cmd/git-rewind@latest
```

Or build it yourself:

```bash
git clone https://github.com/neomikhe/git-rewind
cd git-rewind
go build -o git-rewind ./cmd/git-rewind
```

Put the binary anywhere on your `PATH`. Because Git dispatches `git <name>` to an executable
called `git-<name>`, **`git rewind` then works as a native subcommand** — no aliases, no
configuration.

Archives for Linux, macOS and Windows on amd64 and arm64 are published on the
[Releases](https://github.com/neomikhe/git-rewind/releases) page, with a `checksums.txt`
(SHA-256) to verify them against. Homebrew, Scoop, AUR and winget packages are planned.

Every archive also carries a build provenance attestation signed by GitHub, which proves it
was built by this repository's release workflow from the tagged commit — something a
checksum published next to the file cannot prove. With the
[GitHub CLI](https://cli.github.com/), where `ARCHIVE` is the file you downloaded:

```bash
gh attestation verify ARCHIVE --repo neomikhe/Git-Rewind --signer-workflow neomikhe/Git-Rewind/.github/workflows/release.yml
```

Add `--source-ref refs/tags/vX.Y.Z` to also pin the exact release.

The macOS binaries are not notarized. If you downloaded the archive with a browser and macOS
refuses to run `git-rewind`, verify the archive as above and, only if that succeeds, remove the
quarantine flag with `xattr -d com.apple.quarantine ./git-rewind`. `go install` builds the
binary on your machine and never runs into this.

**Requirements:** `git` 2.19 or newer on your `PATH` at runtime, and Go 1.26+ if you build
from source.
Linux, macOS and Windows are all supported and all tested in CI.

## Usage

| Command | What it does |
|---|---|
| `git rewind` | Interactive timeline: browse events, open a rescue, approve it. Needs a terminal. |
| `git rewind last` | Print the rescue for the most recent mistake. Changes nothing. |
| `git rewind last --yes` | Apply that rescue. A backup branch is created first. |
| `git rewind last --yes --force` | Also allow it when the rescue would discard uncommitted changes. |
| `git rewind find "<text>"` | Search unreachable commits by message and file contents. Read-only. |
| `git rewind explain` | Diagnose the repository right now: HEAD, working tree, last event, what is recoverable, whether Git reports damage. Read-only. |
| `git rewind version` | Print the version, commit and platform — worth including in bug reports. |
| `git rewind -h` | List the commands and flags. (`git rewind --help` makes Git look for a manual page instead.) |

`last`, `find` and `explain` all accept `--json` for scripting. The document carries a
`schema` field so a consumer can tell when the shape changes, errors still go to stderr with
a non-zero exit, and `--json` never changes what a command *does* — a dry run stays a dry
run. Flags may come before, after or between the words of the search text; after `--`,
everything is text.

```console
$ git rewind explain --json | jq '.rescue.name, .unreachableCommits'
"recover-after-reset-hard"
1
```

## What it can rescue

| Rescue | When it applies |
|---|---|
| Recover commits discarded by `reset --hard` | A reset stranded a commit that still exists |
| Undo the last amend | An amend replaced a commit that is still recoverable |
| Undo a rebase | A rebase rewrote the branch and the old tip survives |
| Undo a merge | `HEAD` is the merge commit you just made |
| Restore a deleted branch | A branch you left no longer exists, but its tip does |
| Restore a dropped stash | A `git stash drop` left a stash that git has not collected yet |
| Undo the last commit, keeping the changes | `reset --soft`, changes stay staged |
| Undo the last commit, discarding the changes | `reset --hard`, with the warning it deserves |

Each one ships with an integration test that builds a genuinely broken repository, runs the
rescue, and verifies the repository came back.

What it cannot bring back is work Git never had — changes that were never committed or
stashed — or commits Git has already deleted. By default Git keeps an unreachable commit for
30 days while the reflog still lists it, and otherwise only until it is two weeks old.

## Is it safe?

This is a tool that runs destructive Git commands on your repository, so the honest answer
matters more than a reassuring one. Four guarantees, each enforced in code rather than by
convention:

- **Dry-run by default.** Detecting a rescue never changes anything. The commands are
  printed before a single one can run, and applying them takes an explicit `--yes` or a
  keypress in the confirmation panel.
- **A backup branch, always.** Before any destructive operation, the current state is saved
  to `backup/rewind-<timestamp>`. `--yes` skips the prompt; there is no flag, anywhere, that
  skips the backup. If a rescue turns out to be the wrong call, your previous state is a
  branch away.
- **Uncommitted changes are never touched silently.** A backup branch preserves commits, not
  your working tree — so any rescue that would overwrite uncommitted work is *refused* on a
  dirty tree until you explicitly force it. The check runs again at the moment you apply,
  so changes made after the rescue was shown are caught too, and a rescue is refused if
  `HEAD` moved in the meantime. One exception comes from Git itself: files your
  `.gitignore` excludes count as disposable, so a `reset --hard` to a commit that tracks the
  same path replaces them without either Git or git-rewind treating that as a change.
- **Nothing here reimplements Git.** Every operation shells out to your own `git` binary
  using plumbing commands and stable `--format` output. There is no bespoke object-database
  code that could corrupt a repository. It makes no network requests of its own; in a partial
  clone, Git itself may download a missing object when a command reads it.

Backing that up: **8 rescues, 7 reproducible broken-repository fixtures**, and a test suite
that builds real repositories in real breakage — `reset --hard`, amend, deleted branch,
rewriting rebase, merge, detached HEAD, dropped stash — and asserts each rescue actually
fixes them. CI runs the whole suite on Linux, macOS and Windows on every push, with the race
detector on Linux and macOS.

If you find a case where a rescue does the wrong thing, that is the most valuable issue you
can open.

## How it works

```
git reflog ──┐
             ├─▶ classified timeline ─▶ a rescue recipe ─▶ a plan ─▶ preview ─▶ backup ─▶ apply
git fsck ────┘   (what, when, risk)      (detect only)     (commands
                                                            + warnings)
```

Reflog entries are parsed from a fixed `--format` string, classified by operation and by how
dangerous they are to committed work, and cross-referenced with unreachable objects so each
history-rewriting event carries the commit it stranded. A *recipe* inspects that state and
returns a plan; recipes never execute anything. A separate safety layer creates the backup
and runs the plan. The interactive and non-interactive front ends share all of it, so they
cannot drift apart in how careful they are.

## Compared with doing it by hand

`git-rewind` runs the same commands you would. The difference is everything around them:

| | By hand | With `git-rewind` |
|---|---|---|
| Working out what happened | Read `git reflog` and decode `HEAD@{3}` | Plain-language timeline with risk levels |
| Finding lost commits | `git fsck --lost-found`, then inspect hashes | Shown attached to the event that stranded them |
| A safety net | You remember to branch first — or you don't | A backup branch, created automatically, every time |
| Knowing what will run | You type it, under pressure | Shown and explained before anything runs |
| Uncommitted changes | `reset --hard` takes them with it | Refused unless you explicitly force it |
| Learning Git | Copy an answer, forget it by next month | Every rescue shows the real commands and why |

**Prior art:** `git-rewind` is not the first tool for undoing Git operations —
[`ugit`](https://github.com/Bhupesh-V/ugit) is well worth knowing about. The angle here is
the contextual timeline (what happened, how risky it was, what it left recoverable), the
mandatory backup branch, and showing you the underlying Git so you need the tool less over
time.

## Contributing

The `Recipe` interface is deliberately small, and new rescues are the most useful
contribution:

```go
type Recipe interface {
    Name() string
    Title(p *i18n.Printer) string
    Detect(ctx context.Context, repo *Repo) (*safety.Plan, error)
}
```

A recipe **detects and describes; it never executes**. It returns a `Plan` — commands,
warnings, and whether the working tree would be overwritten — and the safety layer runs it,
after creating the backup branch. That split is what makes a contributed rescue safe to
trust.

Four steps:

1. **Add a fixture** in `internal/scenario` that reproduces the mistake, with a `Verify` that
   asserts the damage is real *and* the lost work still exists.
2. **Implement `Detect`.** Return `(nil, nil)` when the recipe does not apply. Key it so the
   plan can only ever affect the branch where the mistake happened — most rescues require the
   mistake to be the last thing that moved `HEAD`, precisely so a rescue can never reset an
   unrelated branch after a checkout.
3. **Register it in `All()`**, ordered so specific, evidence-based recoveries come before
   generic offers.
4. **Write the integration test**: build the broken repository, apply the rescue, assert it
   is actually repaired.

Titles and warnings go through `core/i18n`, so a new recipe needs an English and a Spanish
message; a missing one fails the catalogue test.

Two suites then check the work automatically. `TestAllRecipesAreWellFormed` rejects an empty
or duplicate name and a missing title in either language. `TestEveryPlanHonoursTheSafetyContract`
runs every recipe against every fixture and rejects a plan with no commands, a command with no
explanation, a plan with no warning, or — most importantly — **a plan that overwrites the
working tree without declaring `DiscardsChanges`**, which is what stops the dirty-tree guard
from silently letting a rescue destroy uncommitted work.

```bash
go test ./...            # the full suite
go test -cover ./...     # coverage
golangci-lint run ./...  # lint (gosec included)
```

## Language

git-rewind speaks English and Spanish. It picks the language from `GIT_REWIND_LANG`, then a
`language` key in `git-rewind/config.json` inside your OS configuration directory, then your
`LANG`/`LC_ALL` locale, falling back to English.

```console
$ GIT_REWIND_LANG=es git rewind explain
Estado del repositorio

  HEAD             en la rama main, en d7f8831
  Área de trabajo  1 cambio sin commitear — la rama de copia de seguridad no los conserva
  Último evento    hace 1m  Moviste la rama a HEAD~1 (1 commit quedó sin rama, se puede recuperar)
  Inalcanzable     1 commit que ninguna rama ni etiqueta alcanza, todavía recuperable
```

Everything you read is translated, including the rescue titles, their warnings and the whole
interactive interface. Git's own words never are: refs, hashes and the commands a rescue will
run stay exactly as you would type them.

## Stability

The version is still 0.x, but these parts are already a contract, and tests pin them:

- **Commands and flags.** `last`, `find`, `explain`, `version` and the flags `--yes`,
  `--force`, `--json`, `--messages` and `--limit` keep their names and meaning. A breaking
  change waits for a new minor version before 1.0, a new major version after it, and is
  announced in the release notes.
- **`--json`.** Every document carries `"schema": 1`. Under the same number, fields may be
  added, but none is renamed, removed or changes type, and an empty list is `[]`, never
  `null`. `rescue.name`, `lastEvent.kind` and `lastEvent.risk` are identifiers: the same in
  every language, never renamed, though new ones can appear.
- **Exit status.** Zero when the command did what it was asked, including when there was
  nothing to undo. Otherwise non-zero, with the reason on stderr; with `--json`, stdout is
  then empty. Except after `help`, an unknown flag or argument is an error, never ignored.
  `last` and `explain` need a working tree, so they can fail in a bare repository.
- **Safety.** No release weakens the dry run by default, the backup branch before every
  change, or the refusal to discard uncommitted work without `--force`.

Not covered: the wording and layout of the text output, the interactive screens and their
keys, which rescue `last` picks when several apply, and the Go packages under `core/`.

## Status

Early releases (0.x), under active development. The engine, all eight rescues, both front
ends, `find`, `explain`, `--json` and the Spanish translation work and are tested on Linux,
macOS and Windows. Homebrew, Scoop, AUR and winget packages are next. 1.0 follows once
feedback from real repositories is in and no known bug can lose work.

## License

[MIT](LICENSE).

---

## Español

**Deshaz errores de Git — con copia de seguridad automática y los comandos exactos a la vista antes de ejecutar nada.**

Has hecho `git reset --hard`, o un `amend` sobre el commit equivocado, o has borrado una rama
que todavía tenía trabajo. Si llegaste a commitearlo, casi con toda seguridad sigue ahí, pero
recuperarlo implica leer el `reflog`, descifrar `git fsck` y escribir otro comando destructivo
justo en el peor momento para improvisar.

`git-rewind` lee ese estado por ti, lo explica en lenguaje llano y te ofrece el rescate como
una vista previa que tú apruebas.

**Instalación**

```bash
go install github.com/neomikhe/git-rewind/cmd/git-rewind@latest
```

Con el binario en el `PATH`, Git lo invoca como subcomando nativo: `git rewind`.

**Uso**

- `git rewind` — línea de tiempo interactiva: navega los eventos, abre un rescate, apruébalo.
- `git rewind last` — muestra el rescate del último error. No cambia nada.
- `git rewind last --yes` — lo aplica, creando antes una rama de backup.
- `git rewind find "<texto>"` — busca trabajo perdido en los commits que ninguna rama alcanza,
  por mensaje y por contenido. Solo lectura.
- `git rewind explain` — diagnostica el estado actual del repositorio. Solo lectura.
- `git rewind -h` — enumera los comandos y las opciones.

No puede recuperar lo que Git nunca tuvo (cambios que no llegaste a commitear ni a guardar en
un stash) ni los commits que Git ya borró: por defecto los conserva 30 días mientras el reflog
los recuerda y, si no, solo hasta que cumplen dos semanas.

**¿Es seguro?**

- **Simulación por defecto.** Detectar un rescate nunca modifica nada; los comandos se
  imprimen antes de que pueda ejecutarse ninguno.
- **Siempre hay copia de seguridad.** Antes de cualquier operación destructiva se guarda el
  estado actual en `backup/rewind-<timestamp>`. No existe ninguna opción que se salte ese
  backup.
- **Nunca se tocan los cambios sin commitear en silencio.** Un rescate que sobrescribiría el
  working tree se rechaza si hay cambios pendientes, salvo que lo fuerces explícitamente. La
  comprobación se repite justo al aplicar, y el rescate se rechaza si `HEAD` se movió
  entretanto. La única excepción viene del propio Git: los archivos que excluye tu
  `.gitignore` se consideran desechables, así que un `reset --hard` a un commit que versiona
  esa misma ruta los reemplaza.
- **No se reimplementa Git.** Todo se delega en tu propio binario `git`. La herramienta no
  hace peticiones de red; en un clon parcial, es el propio Git quien puede descargar un objeto
  que falte.

Respaldándolo: **8 rescates y 7 repositorios rotos reproducibles**, con tests de integración
que rompen un repositorio de verdad y comprueban que el rescate lo arregla. CI en Linux,
macOS y Windows.

**La herramienta habla español entero**: la línea de tiempo, los tres comandos, los títulos y
avisos de los rescates y toda la interfaz interactiva. Se elige el idioma con
`GIT_REWIND_LANG=es`, o dejando `{"language": "es"}` en `git-rewind/config.json` dentro de tu
directorio de configuración; si no, se detecta desde `LANG`.

Los comandos de git, las ramas y los hashes nunca se traducen: son exactamente lo que vas a
teclear.
