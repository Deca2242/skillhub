# Changelog

Notable changes to skillhub are recorded in this file, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Fixed

- On a volume that ignores case, a folder of parked skills stored as `off` or `Off` is treated as `OFF/`: its skills are listed as
  disabled and can be adopted. A folder `off` with its own `SKILL.md` is an ordinary skill, and nothing in it is read as parked.
- On macOS, refusing to remove a plugin or provider skill that is a git clone says why, and that the clone can be deleted by hand.

## [0.2.0] - 2026-12-22

Version 4. Linux binaries for `amd64` and `arm64`; they also run inside Windows with WSL2. macOS and native Windows are not
supported yet.

### Added

- Behavioral capabilities before the diff in `updates show`, `updates apply`, `skills install` and the terminal
  interface: network, commands, scripts, executables, sensitive paths, credentials, allowed tools and sensitive
  instructions, with file and line evidence, unread files and a separate line for mere mentions. Rule-based, never
  presented as a proof of safety.
- Estimated context weight (`tokens ≈ characters / 4`): `skills list --sort weight`, `skills weight [--agent <id>]
  [--json]`, sorting by weight in the Skills tab (`y`) and each agent's always-loaded total in the agent selector
  (`g`).
- Detection of global skills with a similar purpose that some agent sees at once: `skills similar [--json]`, a
  `similar` filter in `f` and a note in the skill panel. Informational only; it never proposes removing anything.
- Install missing global skills from another machine's `npx skills` lock with `skills install --from-lock` and from
  the source field of the Install tab, with validation, full review, one approval and one undo for the whole batch
  (up to 25).
- Update checking, review, apply, skip, undo and `recover` for skills installed from websites
  (`/.well-known/agent-skills/`).
- Install, review and update skills of public GitHub repositories without `gh`, or without a `gh` session, through `curl`
  and without credentials. GitHub allows 60 requests per hour this way; when they run out, the message says when to retry.
  `gh auth login` is still recommended for daily use and private repositories.

### Changed

- Pressing `ctrl+c`, sending `SIGTERM` or closing the terminal on the command line now cancels reads, checks and preparations immediately
  (exit codes `130`, `143` and `129`), treats a signal during confirmation as “no”, lets an ongoing write finish or roll back
  (with a 3-minute deadline) and stops `updates apply --all` before the next skill. A second `ctrl+c` or
  `SIGTERM` exits immediately during a read or prompt and repeats the message during a write.
- The terminal interface no longer cuts a write when it gets `SIGTERM` or its terminal closes: the write finishes or
  rolls back, and then the app exits.
- Confirming an update shows its risk and what changes in behavior, also for each skill of “apply all” and of a batch
  from another machine's lock; it cannot be confirmed while that is still loading.

### Fixed

- Terminal interface: the Updates tab fits the window with skills that could not be checked, long texts say how much is
  left (“1–20 of 25”), keys that do nothing are no longer offered, errors say what to do next and no Spanish text shows in English.

## [0.1.0] - 2026-12-22

First public beta (`v0.1.0`). Linux binaries for `amd64` and `arm64`; they also run inside Windows with WSL2.
macOS and native Windows are not supported yet.

### Added

- Inventory of skills by agent, update detection from GitHub, and a review of the diff before approving an update
  (version 1).
- Skill management from one place: install, enable, disable, link and remove; a history to undo changes and recover
  interrupted operations (version 2).
- Search and browse the public skills.sh catalog from the terminal interface and the command line.
- Reversible removal of global skills and of independent copies in the current project.
- Skills grouped by theme: the Skills tab opens grouped by theme, each skill shows what it is for, its theme and its
  technologies, and `skillhub skills list --by-theme` / `--theme <id>` do the same on the command line.
- Correct the themes of a skill by hand (`t` in the Skills tab, or `skillhub skills themes <id> --set` / `--auto`).
- Popular skills by theme in the Install tab (`t`) and with `skillhub skills popular --theme <id>`.
- Copy skills into the current project from another project or from your global skills, by skill or by theme, as one
  reversible operation (`p` in the Install tab, or `skillhub project copy`).
- Skills that the project's `skills-lock.json` records but whose folder is missing are shown as missing in the
  project, and can be installed again at the recorded commit or copied from a matching global skill.
- Optional AI summary of what a skill is for, with an OpenAI-compatible API you configure. It is off by default, sends
  only a short excerpt with no tools, keeps the key out of arguments and disk, and validates the answer.
- English and Spanish interface, chosen with the `language` setting or from `LANG`.
- `skillhub --version`, and Linux binaries with SHA-256 checksums.

### Changed

- When a skills folder cannot be read, skillhub says so and refuses the plans that would depend on it, instead of
  treating the folder as empty.
- The theme view separates your global skills from the ones of the current project.
- Disabling and linking say the real reason when they refuse a skill whose folder is a link.
- When agents share one skills folder through a link, every plan counts each link once, names all the agents it reaches
  and warns that they share the folder.
- `skillhub check` names the clones it could not read instead of leaving them out.
- Faster inventory and checks; time and size limits on external queries.
- Smoother terminal interface while loading data and reviewing changes; command-line help organized in groups, with
  examples and completion.

### Removed

- The draft skill packs (`skillhub packs`): copying skills into a project replaces them.

### Fixed

- Validation of paths and links, and cleanup of incomplete copies when an operation fails.
- A `.skill-lock.json`, `~/.agents` or skills folder kept behind a symbolic link is preserved, and an interrupted operation can be
  recovered through it.
- An interrupted operation can be recovered after another tool created, changed or deleted the skills lock meanwhile; the
  entries of other tools are kept.
- Health no longer offers to park lock entries that belong to a plugin or another provider.
- Removing a skill never takes a disabled copy, nor its lock entry, while another one is active under the same name.
- A skill cannot be installed under a name skillhub reserves.
- A host named like a file of the skill no longer hides a network warning.
- A damaged history record is refused instead of being used as a path.
- The Skills tab keeps every ignored skill, and `r` retries a failed load.
- A rejected `ai_key_env` value is no longer repeated in the message.
