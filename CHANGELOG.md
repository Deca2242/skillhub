# Changelog

Notable changes to skillhub are recorded in this file, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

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
