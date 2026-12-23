[Español](README.es.md)

# skillhub

skillhub shows you which skills your AI agents have and lets you review every change before applying
it, without walking through each agent's folder by hand.

A *skill* is a folder with instructions for an agent (a `SKILL.md` file) and, sometimes, scripts or
other files the agent uses for a task. If you installed skills for Claude Code, Codex, OpenCode, Pi or
any of the more than 70 other agents skillhub recognizes (Gemini CLI, GitHub Copilot and Cursor, among
others), skillhub gathers them in a single inventory and tells you which agents see each one.

It is a terminal app, with an interactive interface and a command line. With it you can:

- see your skills and filter them by agent;
- find broken links and duplicate copies, and fix them;
- review the updates published on GitHub or websites and apply only the ones you approve;
- install, enable, disable, link and remove skills, with the plan in view and the option to undo.

skillhub never changes your skills on its own: neither the update check nor the background review
applies anything. What asks for confirmation and what can be undone is in
[Approval, undo and recover](#approval-undo-and-recover).

*This is what the Skills tab looks like, by themes (trimmed example, with test data):*

```text
skillhub   1 Skills (17)  2 Updates  3 Install  4 Health (26)   h history • c settings
17 skills · 12 enabled · 5 disabled · 0 with update · 11 with problems
╭─────────────────────────────────────────╮╭───────────────────────────────────────────────────────╮
│ Skills (17)                             ││ tui-design                                            │
│ ── Global (14) ──                       ││ What it is for: designing terminal user interfaces,   │
│ ▾ Design & UI (2)                       ││ creating TUI layouts, choosing TUI color schemes      │
│   ● bubbletea-code-review  Reviews B…   ││ Theme: Design & UI                                    │
│   ● tui-design             designing…   ││                                                       │
│ ▸ Security (2)                          ││ In skillhub: enabled                                  │
│ ▾ Other (3)                             ││ Available in: Claude Code, Codex and Pi               │
│   ● grill-me               grill-me     ││ Source: owner/tui-design                              │
│   ⚠ humanizer              own copy     ││ Activity in skillhub: no activity recorded            │
│ ── Current project (3) ──               ││                                                       │
│ ▾ Testing (1)                           ││ [x] Ignore   [enter] See all                          │
│   ● go-testing             Go tests, …  ││                                                       │
│ ▸ Security (2)                          ││ Original description: Use this skill when designing…  │
╰─────────────────────────────────────────╯╰───────────────────────────────────────────────────────╯
d disable • e remove • l choose agents • enter see all • v view SKILL.md • x ignore • /
search • f filter • g view by agent • w view as list • ? help • q quit
```

## Install and try it

### Use a published binary

When a release is published, download from [GitHub Releases](https://github.com/Deca2242/skillhub/releases)
the `.tar.gz` file for your architecture and the `checksums.txt` of the same version. You do not need Go.
Save only those two files in an empty folder and, from there, verify the checksum before extracting
the binary:

```bash
sha256sum --check --ignore-missing checksums.txt
```

Continue only if the downloaded file is listed as verified. This example is for Linux on
`amd64` (x86-64); on `arm64` (AArch64), use `skillhub_linux_arm64.tar.gz`.

```bash
tar -xzf skillhub_linux_amd64.tar.gz skillhub
install -Dm 0755 skillhub "$HOME/.local/bin/skillhub"
```

### Install with `go install` or build from source

You need Go 1.27. To install directly from GitHub:

```bash
go install github.com/Deca2242/skillhub/cmd/skillhub@latest
```

Or clone the repository and build from its root folder:

```bash
go build -o bin/skillhub ./cmd/skillhub
install -Dm 0755 bin/skillhub "$HOME/.local/bin/skillhub"
```

### Check the installation

With `$HOME/.local/bin` in your `PATH`, run:

```bash
skillhub --version
skillhub scan
```

`--version` shows the version and, when available, the commit and its date. A local build with no
published version shows `dev`. If you did not copy the binary to your `PATH`, use its path, for
example `./bin/skillhub` when building from source.

`scan` lists your skills without installing or changing anything. To get started you do not need to set
anything else up: no `gh`, no catalog, no background review.

### Three walkthroughs that change nothing

1. **See which skills you have.** Run `skillhub` in a terminal: the interactive interface opens, and its
   Skills tab shows them organized by theme (Design & UI, Security, Testing…), with a line that says
   what each one is for; `w` switches to a flat list with their status and the agents that see
   them. `skillhub skills list --by-theme` does the same on the command line and `skillhub scan` gives
   the inventory as a table (`--json` for scripts).
2. **Filter by agent.** In the Skills tab, `g` picks an agent and keeps only the skills that agent
   sees; `f` filters by status.
3. **Understand a problem.** The Health tab (`4`) explains each finding (broken links, duplicates,
   copies that differ, skills an agent still sees even though they are disabled) and which repair it
   proposes. Nothing is repaired without your confirmation. From the command line: `skillhub doctor`.

In the interface, `?` shows the keys of the tab you are in and `q` quits. Every command has its own
help with `--help`.

## What you can do

| You want to… | In the interactive interface | On the command line |
|---|---|---|
| See your skills by theme and what each one is for | tab **1 Skills**: it opens by themes; `space` folds a theme and `w` switches to the flat list | `skillhub skills list --by-theme` and `skillhub skills list --theme <id>` |
| Fix which themes a skill belongs to | tab **1 Skills**: `t` opens the theme checkboxes (`space` marks, `enter` saves, `a` goes back to automatic) | `skillhub skills themes <skill> --set design,security` or `--auto` |
| Get a one-line “what it is for” written by AI (optional, off by default) | tab **1 Skills**: `s` summarizes the selected skill and `n` all of them; shown only once it is configured | `skillhub skills summarize <skill>` or `--all` |
| See your skills and which agents see them | tab **1 Skills**: `g` filters by agent, `f` by status and `/` searches | `skillhub scan` and `skillhub skills show <skill>` |
| Know whether there are updates and apply them | tab **2 Updates**: `enter` shows the changes and `a` applies; `r` checks now | `skillhub check` and `skillhub updates` |
| Install, enable, disable, link or remove a skill | tab **1 Skills** (`d` disables, `a` enables, `e` removes, `l` chooses agents) and tab **3 Install** | `skillhub skills` |
| Find and fix broken links and duplicates | tab **4 Health**: `enter` shows how to fix it | `skillhub doctor` and `skillhub doctor fix` |
| Search skills on skills.sh, the public catalog | `3 Install`: popular by theme (`t`) and search with `/` | `skillhub skills search` and `skillhub skills popular [--theme theme]` |
| Bring skills from another project or from your global ones into this project | tab **3 Install**, inside a project: `p` asks for the origin, you mark skills or whole themes and `enter` shows the plan | `skillhub project copy --from <path\|global>` |
| Bring global skills from another machine's `npx skills` lock | tab **3 Install**: type the lock path in the source field | `skillhub skills install --from-lock <path>` |
| See how much context your skills load (estimated) | tab **1 Skills**: `y` sorts by weight; `g` shows each agent's total | `skillhub skills list --sort weight` and `skillhub skills weight` |
| Spot global skills with a similar purpose | tab **1 Skills**: `f` filters similar ones; the panel explains why | `skillhub skills similar` |
| See what was done and undo it | `h` opens the History; `z` undoes the last thing | `skillhub history` and `skillhub undo` |
| Get a notice when there are updates | `c` opens the Settings, which say whether it is on | `skillhub background enable` (optional) |

### Example: see the details of a skill

```bash
skillhub skills show agent-browser         # what it is for, theme, status, agents that see it and why, source and activity
skillhub skills show agent-browser --json  # the same in JSON, unescaped
```

### Example: see the skills by theme

```bash
skillhub skills list                       # all of them, by name, with a line saying what each one is for
skillhub skills list --by-theme            # grouped by theme; the themes with the most skills first and “Other” last
skillhub skills list --theme security      # only the ones in the security theme
```

The themes are a fixed list: `design`, `architecture`, `code-quality`, `testing`, `security`,
`docs-writing`, `git-workflow`, `devops`, `data-ai`, `media`, `agent-tools`, `research` and `other`. The
app works them out by itself, with fixed rules, from the name, the description and the headings of the
`SKILL.md`: it uses no AI and no network, and a skill can end up in two themes, in which case it appears
in both. The “what it is for” line is the skill's description without the prefixes aimed at the agent
(“Trigger:”, “Use when”…), cut to its first sentence; the original description stays whole in the
detail. A theme id that does not exist gives an error that lists the valid ones.

If the rules get it wrong, you decide: `skillhub skills themes <skill> --set design,security` sets the
themes of a skill (at least one) and `skillhub skills themes <skill> --auto` deletes your correction and
goes back to the automatic ones. Your choice always wins, even if the skill is updated or the rules
change. If the content of the skill changed since you saved it, it keeps being shown with the note
“may be out of date” and is never deleted on its own; saving it again removes the note. It is stored in
`insights.json`, in skillhub's state directory (next to `state.json`, never in the project), with an
atomic write and under the same lock as the state; it touches neither the skill's folder nor any lock.
If that file is damaged or comes from a version this one does not know, `skills list` and `skills show`
warn about it on the error output and use the automatic themes, and `skills themes` refuses to write and
leaves the file untouched.

### Optional: a “what it is for” line written by AI

Everything above works with no AI. If you want a more human sentence, in the language of the app, you
can ask an OpenAI-compatible API that you configure: an official free tier, OpenRouter, a local model
(Ollama, LM Studio) or any other compatible service. It is off by default and costs whatever the service
you choose charges; skillhub does not guarantee the compatibility, quotas or billing of third parties.

```bash
skillhub settings set ai_base_url https://api.example.com/v1   # https; http only to 127.0.0.1 or [::1]
skillhub settings set ai_model <model>
skillhub settings set ai_key_env MY_API_KEY                    # optional: the NAME of the variable, never the key
skillhub skills summarize go-testing                           # one skill
skillhub skills summarize --all                                # every skill without a summary; asks first with the count
```

- **What is sent:** only the name, the frontmatter description, the headings and the first readable
  paragraph of the `SKILL.md`, up to 4 KiB, as untrusted data. The request has no tools, so the model
  cannot act; it is sent with `curl` to `<ai_base_url>/chat/completions`.
- **The first time** the app shows what is sent and to which address, and asks you to accept it (once per
  address; `--yes` accepts it on the command line). Cancelling sends nothing. A local service can also
  forward the data elsewhere. What is sent is exactly what was shown: if the settings change in between,
  nothing is sent.
- **The key** is read from the variable `ai_key_env` names and handed to `curl` on its standard input: it
  never goes in the arguments, on disk, in a message or on screen.
- **The answer** must be exactly `{"summary": "..."}`: one plain line of up to 140 characters, with no
  links and no Markdown. Anything else (extra fields, tool calls, a cut answer, an HTTP error, a timeout,
  a sentence that carries the key) is discarded and reported, nothing is saved and the automatic line
  stays. Nothing is sent when `insights.json` is damaged (the answer could not be saved) or when the
  `SKILL.md` of the skill is a link that leads out of its folder.
- **It is paid once per skill:** a valid summary is saved in `insights.json` with `summary_source: "ai"`,
  its language and the content it was written for, and it is not asked again, even if you change the
  model. If the skill changes, the saved sentence keeps being shown with the note “may be out of date”
  and is never deleted on its own; the skill is pending again for `--all`, and asking for it again
  asks for confirmation first. In another language the automatic line is shown and the saved sentence
  stays. There are no automatic retries; a batch stops at the first failure, and `esc` cancels a batch
  in the interface, keeping what was already saved.
- The AI only writes the sentence: it never changes the themes nor your corrections.

### Example: review an update before applying it

```bash
skillhub check                  # looks for updates on GitHub and websites; applies nothing
skillhub updates list           # the pending and the blocked ones
skillhub updates show <skill>   # its capabilities, risk labels, files and diff
```

Up to here no skill has changed: `check` prepares each update in a folder of skillhub's own and saves
what it found in its state. The diff is the lines that change. The risk labels warn, for example, that
an update “touches scripts”, asks for “new permissions” or brings “suspicious text”; they inform, but
they do not decide. If the update convinces you, `skillhub updates apply <skill>` shows what it is
going to apply and asks for confirmation, and `skillhub undo <skill>` undoes it. With a signed-in
`gh` session, `check` gets a much higher GitHub limit and access to private repositories; without
`gh` or without a session, public repositories are checked through `curl` (limited to 60 requests
per hour). Website skills are always checked through `curl`.

## Compatibility and limits

**Status.** Versions 1, 2 and 3 are finished; version 4 adds behavioral capabilities before the diff,
context weight, similar-skill hints, global installs from another machine's lock, website updates and
clean interruption. skillhub is developed and tested on Linux.

| System | Architecture | Release binary |
|---|---|---|
| Linux | `amd64` (x86-64) | `skillhub_linux_amd64.tar.gz` |
| Linux | `arm64` (AArch64) | `skillhub_linux_arm64.tar.gz` |
| Windows with WSL2 | `amd64` or `arm64` | The Linux binary, installed inside WSL2 |
| macOS and native Windows | — | Not supported yet, no binaries |

The `background` commands manage the background review on Linux and require systemd in the user
session. The inventory and the manual review do not require systemd.

**Where it looks.** In the store, `~/.agents/skills` (the shared folder where `npx skills` installs), and
in the global skills directory of each agent it knows. Its table of agents comes from the `npx skills`
documentation; if on your machine an agent keeps its skills somewhere else, correct it as explained
[below](#if-an-agent-keeps-its-skills-somewhere-else).

**If it cannot read a folder.** If a folder or a file of a skill cannot be read (for example, because of
permissions), skillhub shows the skills it did read, writes “Could not read <path>” on the error output
(with the cause when it knows it) and, in the TUI, the same warning at the top of every screen. What is
refused while something is unreadable:

- **Refused, when planning and again when applying:** remove (also a group), disable, link, unlink,
  adopt from `OFF/` and every Health repair. They all decide from a complete observation of the folders
  of all agents, and what was not read could be exactly what changes the result. The message names the
  path and says nothing was changed. In Health no repair is offered in the meantime.
- **Not refused because of a folder that is not theirs: enable and install.** They do not observe all
  the folders: they read only the specific paths they need. Install checks that its destination does
  not exist (a verified absence, not an assumed one) and enable reads the store. If that specific path
  cannot be read, the operation fails without changing anything; if the unreadable one is another,
  they keep working.
- **A folder that was verified not to exist is not a problem:** it produces no warning.

The output of `skillhub scan --json` stays the same list; the warning goes to the error output. Check
the path that is named and run it again.

**What it leaves out.** The skills brought or managed by another tool (Claude Code plugins, the own
folders of some agents, such as Cursor and Codex, and the copies managed by gentle-ai), the project-level
ones (except to remove independent copies in the current project, as detailed further down) and whatever
you put in the `ignore` list of the [settings](#settings).

**Where each skill comes from.** skillhub recognizes three sources, and only the first two receive
updates:

| Source | How it recognizes it | Updates |
|---|---|---|
| Installed with `npx skills` or with skillhub | An entry in the `npx skills` lock: the file where `npx skills` records what it installed, `~/.agents/.skill-lock.json` (or `$XDG_STATE_HOME/skills/.skill-lock.json`) | Checked on GitHub. The ones installed from a website are checked against that website |
| Cloned with git | A folder with `.git` and a GitHub remote | Checked on GitHub and applied only if the clone is clean and can advance without merging (fast-forward); otherwise the update stays blocked and the clone is not touched. A clone that does not follow a remote branch is not checked |
| No source | Any other folder with a `SKILL.md` | There is nothing to compare it with |

**Tools it uses.** Viewing your skills only uses `git`, and only for the folders that are git clones.
The other features use these tools:

| Tool | What for |
|---|---|
| `gh`, with a signed-in session (`gh auth login`) | Recommended for checking updates and installing or reinstalling from GitHub (much higher limit and private repositories); without `gh` or without a session, public repositories fall back to `curl` |
| `git` | Recognizing, checking and updating the skills you cloned with git |
| `curl` | Searching skills.sh, installing from a website, checking website skills, and public GitHub repositories when `gh` is missing or has no session (no credentials, 60 requests/hour, redirects restricted to `https://api.github.com/`, git blob SHA verified) |
| `systemctl --user` (systemd) | The background review |
| `notify-send` | Desktop notifications |

### If an agent keeps its skills somewhere else

The agent table brings the global skills directory of each one. If on your machine an agent uses
another, correct it in `~/.config/skillhub/agents.local.toml` (or under `XDG_CONFIG_HOME`). Each
`[[agent]]` table takes `id` and `global_dir`, and optionally `reads_universal` (`true` if the agent
also reads the store, `~/.agents/skills`). An `id` that is already in the table corrects that agent and
a new one adds it. An invalid file is rejected naming the key.

```toml
# Codex keeps its skills in ~/.codex/skills and also reads ~/.agents/skills.
[[agent]]
id = "codex"
global_dir = "~/.codex/skills"
reads_universal = true

# Pi lives in ~/.pi/agent.
[[agent]]
id = "pi"
global_dir = "~/.pi/agent/skills"
reads_universal = false

# Kilo lives in ~/.kilocode.
[[agent]]
id = "kilo"
global_dir = "~/.kilocode/skills"
reads_universal = false
```

The complete, commented example, with the optional fields of version 2, is in
[`internal/data/agents.local.example.toml`](internal/data/agents.local.example.toml).

## Approval, undo and recover

No review, timer or notification changes your skills: they only change when you run an action. What
varies by command is how you approve it.

| How it is approved | Commands | What you see first |
|---|---|---|
| You confirm in the terminal | `updates apply`; `skills install`, `remove`, `disable`, `enable`, `link`, `unlink` and `adopt-off`; `doctor fix`; `undo v2:<action>` | `updates apply` shows each update, the version it leads to and its risk labels. The others show their plan: the steps, the affected agents and an identifier |
| You approve with options, no question | `updates apply --yes`; `--yes --plan <id>` on the management commands | `updates apply --yes` approves the updates that are pending at that moment, without showing them to you. `--yes --plan <id>` approves only the plan you saw before (for example, with `--dry-run`), and refuses if it changed |
| It acts when run | `updates skip`, `undo <skill>` of an update, `recover`, `settings set`, `background enable` and `background disable` | Nothing, unless you use `--dry-run`, which all of them accept. `undo` asks for a separate confirmation if the folder changed after applying |

`--dry-run` shows what the command would do without changing anything. Without a terminal, the commands
that ask for confirmation refuse, unless you approve them with options. The other commands (`scan`,
`check`, `updates list`, `updates show`, `history`, `doctor`, `settings show`, `background status`,
`skills search` and `skills popular`) do not change your skills; some save data of skillhub's own, such
as the result of a check or a cache.

In the interactive interface, applying, undoing and every management operation show a summary and wait
for your confirmation (`y` or `enter`; `n` or `esc` cancels). Skipping a version (`o`), ignoring a
skill (`x`) and changing a setting act immediately and do not touch the files of any skill.

### Undo

Before applying an update or a management operation, skillhub saves a backup copy of what it is going
to change; in the help and in the output it is called a *snapshot*. With it you can undo:

- **An applied update:** `skillhub undo <skill>`; `--to <snapshot>` chooses another copy instead of the
  one from the last apply. If the folder changed after applying, `undo` first saves a copy of its
  current state and asks for a separate confirmation.
- **A management operation** (install, remove, enable, disable, link, unlink or repair): when it
  finishes, each one says how to undo it, for example `skillhub undo v2:disable --to <snapshot>`. That
  undo shows its plan, is approved the same way as the operation and refuses if something changed
  afterwards (and for a project skill, it requires reopening skillhub from that same project). An undo
  cannot be undone.

`skillhub history` lists what was applied, undone, skipped or recovered. In the interface, `z` undoes
the last thing you did in the session and, in the History (`h`), `u` undoes the chosen operation.

### If an operation is interrupted

If skillhub is cut off in the middle of a write, it leaves a record of the operation and does not
repair it on its own:

- applying, skipping, undoing and the management operations refuse, and explain why, until you run
  `skillhub recover`; if what was cut off was an update or an undo, every command also warns about it;
- when it opens, the interactive interface says so and shows nothing else until it is resolved: `r` or
  `enter` runs the same `recover`, and `q` quits.

`recover` resolves the operation: it reverts it if it had not completed or finishes closing it if it had
already completed. With no pending operation, it deletes the incomplete leftovers: backup copies
that were not finished and the copy of an install that was cut off. `skillhub recover --dry-run` says
what it would do.

### Interrupting skillhub (`ctrl+c`, `SIGTERM` or closing the terminal)

- **Read, check or preparation:** the first signal cancels immediately and exits with `130` (`SIGINT`),
  `143` (`SIGTERM`) or `129` (`SIGHUP`, when the terminal closes); a second `ctrl+c` or `SIGTERM` exits
  right away.
- **Confirmation prompt:** the first signal counts as “no”; a second exits right away.
- **Write in progress:** the first signal prints “finishing the change…” and lets it finish or roll back
  within a 3-minute deadline (after which it fails and rolls back). A second signal repeats the notice.
  `updates apply --all` finishes the current skill and skips the rest. `SIGKILL` still needs `recover`.
- **Terminal interface:** `SIGTERM` and closing the terminal do the same: the write finishes or rolls back
  and the app exits on its own. During a write, `q` and `ctrl+c` do not exit: they tell you to wait.

### Do not use `npx skills` at the same time

`npx skills add`, `update` and `remove` rewrite the `npx skills` lock with no protection at all, and
skillhub cannot prevent it. Do not run them while skillhub is changing your skills (when applying,
undoing, recovering or managing one). When applying or undoing an update, skillhub reads the lock again
before writing and reverts if it changed; but if `npx skills` writes afterwards from an earlier read,
the skill will appear as locally modified.

## Reference

The details of each part, for when you need them.

### Commands

```text
skillhub                                    opens the interactive interface, in a terminal
skillhub tui                                opens the interactive interface
skillhub scan [--json]                      lists the installed skills
skillhub check [--if-due] [--notify] [--exit-code] [--json]
                                            checks for updates; never applies anything
skillhub updates list [--json]              pending and blocked updates
skillhub updates show <skill> [--json]      capabilities, labels, files and diff of an update
skillhub updates apply <skill>... | --all [--yes] [--dry-run]
                                            applies updates after your confirmation
skillhub updates skip <skill> [--dry-run]   skips that version until the author publishes another
skillhub history [--json]                   what was applied, undone, skipped or recovered
skillhub undo <skill> [--to <snapshot>] [--dry-run] [--yes --plan <id>]
                                            undoes an update or a management operation
skillhub recover [--dry-run]                resolves an interrupted operation
skillhub settings show                      shows the settings
skillhub settings set <key> <value> [--dry-run]
                                            changes check_interval, notifications, ignore, language or the ai_* keys
skillhub background status                  says whether the background review is on
skillhub background enable [--dry-run]      turns on the background review
skillhub background disable [--dry-run]     turns it off and deletes its systemd units

skillhub skills list [--by-theme] [--theme <id>]       the skills, with what each one is for; by theme if you want
skillhub skills list --sort weight                     the skills, by the context they load (estimated)
skillhub skills weight [--agent <id>] [--json]         how much context your skills load in each agent (estimated)
skillhub skills similar [--json]                       pairs of skills with a similar purpose; it only informs
skillhub skills show <skill> [--json]                  what it is for, theme, status, agents that see it, source and activity
skillhub skills themes <skill> (--set <themes> | --auto)  corrects the themes of a skill, or goes back to the automatic ones
skillhub skills summarize (<skill> | --all) [--yes]    optional: asks the AI you configured for the “what it is for” line
skillhub skills install <source> [--to <agent>...]     installs from GitHub or a website after reviewing it
skillhub skills install --from-lock <path> [--skill <name>]... [--to <agent>]... [--recorded] [--dry-run] [--yes --plan <id>] [--json]
                                                       installs the skills of another machine's global lock
skillhub skills remove <skill> [--allow-provider]      removes an independent skill (or a provider one with --allow-provider)
skillhub skills disable <skill>                        disables it in all its managed destinations
skillhub skills enable <skill>                         enables it with the links it had
skillhub skills link <skill> --to <agent>              links it in an agent
skillhub skills unlink <skill> --from <agent>          removes its link in an agent
skillhub skills adopt-off                              adopts the skills of ~/.agents/skills/OFF/ as disabled
skillhub project copy --from <path|global> [--theme <id>]... [--skill <name>]... [--dry-run] [--yes --plan <id>]
                                                       copies skills from another project or from your global ones into the current project
skillhub doctor                                        lists the findings; it only reads
skillhub doctor fix <finding> [--repair <type>] [--canonical <path>] [--to <agent>] [--approve-warnings]

skillhub skills search <query> [--limit n] [--json] [--refresh]   searches skills.sh
skillhub skills popular [--theme theme] [--limit n] [--json] [--refresh]   the most installed, by theme
```

The management commands (the second group, except `doctor`) and `project copy` also accept `--dry-run` and
`--yes --plan <id>`. `<agent>` is the `id` of an agent, such as `claude-code` or `opencode`:
`skillhub scan` shows them. In `skills install` and `doctor fix`, `--to` can be repeated or separated
with commas.

### How to refer to a skill

`<skill>` is the name of the skill or its `id`: `lock:<name>`, `parked:<key>`, `git:<path>` or
`dir:<path>`, with the path relative to the home. If a name matches more than one skill, the command
refuses and lists the `id`s: run it again with the `id` you want. In `skills remove` you can give the
store key or the exact identifier (`dir:<path>`, `lock:<name>`, `parked:<key>`,
`project:.agents/skills/<name>` or `project:.claude/skills/<name>`); when anything is ambiguous it
refuses instead of removing several copies by name. Skills in provider areas are rejected by default;
with `--allow-provider` you can plan their reversible removal (it shows an explicit warning that it
only deletes files from the disk without updating the provider's state or manifest, and it is undone
with `skillhub undo`). If a provider skill lives inside a Git clone (`git:<path>`), `--allow-provider`
removes the whole root folder of the clone reversibly, warning which skills it includes.
`_shared/`, diagnostic profiles, symbolic links and non-provider git clones stay blocked.

### JSON output of `skills show`

`skillhub skills show <skill> --json` returns a JSON object with the raw values (unescaped):

- `id`, `name`, `aliases` (optional), `description` (optional): identity and metadata of the skill.
- `skillhub_state`: status in skillhub (`"active"`, `"disabled"`, `"disabled_by_hand"` or `"ignored"`).
- `state` (optional) and `issues` (optional): update status and inventory issues.
- `origin`: source (`kind`, and `lock` or `git_clone` as appropriate).
- `sightings`: list of agents that see it (`harness`, `harness_name`, `kind` and `entry`).
- `locations`: locations detected on disk (`path`, `agent_id`, `kind`, `content_tree_sha`).
- `activity`: skillhub's history for this skill (`at`, `action`, `target`, `v2`, and optionally
  `operation` and `undo`).
- `disabled_since` and `return_to` (optional): date and return agents when it is disabled with skillhub.
- `themes`, `technologies` (optional), `summary` (optional) and `summary_source`: the themes of the skill
  (ids, the main one first and at most two), the technologies it mentions, the “what it is for” line and
  where they come from (`"rules"`: the automatic rules; `summary_source` is `"ai"` when the line is the AI's
  summary of the current content, in the language of the app). A skill disabled with skillhub does not have its
  folder in view and is classified only by its name, with no `summary`. They were added at the end: no
  earlier field changes.
- `themes_source` (`"user"`) and `themes_stale` (optional): they only appear when you corrected the
  themes of the skill with `skills themes`; `themes_stale` is `true` if the skill changed since then
  (“may be out of date”).

### Exit codes

`0` success and `2` error or refusal. `check --exit-code` ends with `1` when there are pending updates;
without that option, having them is still a success. `updates apply` ends with `2` if any update was
rejected or failed. `skills install --from-lock` ends with `2` if any chosen skill was left out.
Cutting a read, check or preparation short with `ctrl+c`, `SIGTERM` or by closing the terminal exits with
`130`, `143` or `129` (if a single write finished, it returns its own exit code).

### Updates in detail

- **The confirmation only covers what was shown.** `updates apply` shows the `id` of each candidate, the
  version it leads to, its risk labels and what changes in behavior (for `--all`, one summary line per
  skill with what appears), and asks for confirmation. If a check replaced a candidate in the meantime,
  it is rejected and has to be reviewed again. `--yes` approves the candidates that are pending at the
  moment it runs, without showing them to you first. Without a terminal and without `--yes`, `apply`
  refuses.
- **What changes in behavior.** Before the diff in `updates show` (and in `updates apply` and
  `skills install`), skillhub lists behavioral capabilities detected by rules over the text: network,
  commands, scripts, executables, sensitive paths, credentials, allowed tools and sensitive
  instructions, plus unread files and a single `Mentions:` line. It comes from text rules and may miss
  things: “No capability changes detected” never means a skill is safe, so read the diff.
  `updates show --json` appends `capabilities` and `unanalyzed` without changing existing fields (or
  sets `capabilities` to `null` and adds `capabilities_error` if analysis failed).
- **A skill you edited by hand** is reviewed with two diffs: your changes (from the registered version to
  the installed one) and the author's (from the registered version to the one in the source repository).
  `updates show` shows them in two sections and, with `--json`, in the fields `registered_to_installed`
  and `registered_to_upstream`; in the interactive interface, `v` toggles between the two views of the
  diff. If the registered version is no longer in the source repository, only the diff from the
  installed one to the source one is shown (`installed_to_upstream` in JSON) and it is noted. Applying
  replaces your changes with the author's version; your changes are kept in a backup copy.
- **`updates apply --all`** leaves out the skills you edited by hand and the blocked ones, and says which;
  the ones you edited are applied by naming them. The rest are applied one after another, and a failure
  neither stops nor reverts the others.
- **Unfinished management operation.** While the record of a management operation exists
  (`operation-v2.json`, in the state directory), `check`, `updates apply`, `updates skip` and `undo`
  (also with `--dry-run`) refuse without writing anything and explain why: “a skill management operation
  is unfinished; run ‘skillhub recover’”. `recover --dry-run` says so, and `recover` resolves it: it
  reverts it if it had not completed or finishes closing it if it had already completed. If an update
  was also left interrupted, a second `recover` resolves it. The background review does not notify or
  save anything in the meantime either.

### Skill management in detail

A managed skill lives only once in the store, `~/.agents/skills/<key>`, and each destination agent that
does not read the store directly sees it through a symbolic link.

- **The plan and its identifier.** Each command first shows its plan: the steps, the links that are
  removed or created, the agents that keep seeing the skill, the links in folders skillhub does not touch
  that will be left broken, the other copies with the same name, the pending updates that will become
  superseded, the agents open right now and which ones should be reloaded afterwards. It ends with the
  plan identifier, which covers the action, the destinations, the copy that is kept, the source and the
  state of the lock.
- **The approval.** Without options, the command asks for confirmation in the terminal, and the
  confirmation only covers the plan it showed. Without a terminal it refuses. `--dry-run` shows the plan
  and writes nothing; if there is an interrupted operation, it refuses just like the real run and asks
  for `skillhub recover`. `--yes` requires `--plan <id>`, the identifier of a plan you saw: for example,
  `skillhub skills disable my-skill --dry-run` and then
  `skillhub skills disable my-skill --yes --plan <id>`. Without `--plan`, `--yes` refuses and explains
  how to get it.
- **Plan changed.** When approving, skillhub calculates the plan again. If it is no longer the one you
  approved (for example, because a new link appeared or the lock changed), it refuses, shows the new
  identifier and runs nothing: it never silently runs a regenerated plan.
- **Install.** From GitHub: `owner/repo`, `owner/repo@skill`, `owner/repo/path` or the URL
  `github.com/o/r/tree/ref/path`. Also from a website that publishes its skills at
  `/.well-known/agent-skills/`, as `npx skills add <url>` does: `https://site@skill`, for example
  `skillhub skills install https://uizze.sh@ui-taste` (without `@skill`, the site must publish only one).
  Before the plan it shows the complete review of the prepared copy: what the skill brings (detected
  capabilities), files, risk labels and diff against an empty folder. Every install carries the label “new permissions”, because the whole skill is new on
  this machine. Without `--to`, the destinations are the detected agents that are proposed; it is a
  proposal you approve with the plan, never an automatic permission. The identifier of an install ends
  in `@<milliseconds>`: it is the time recorded by its lock entry, and with it `--yes --plan` calculates
  exactly the same plan again. While there is a pending operation, install refuses before writing
  anything and asks for `skillhub recover`. GitHub errors (a repository or a ref that does not exist,
  the rate limit with the local retry time, gh with no session, neither gh nor curl installed, or no network) are explained in plain words.
- **The prepared copy** for the review lives in `~/.agents/.skillhub/staging/` only while it is in use:
  if the plan is not applied (`--dry-run`, a refusal, a changed plan or a confirmation that does not
  arrive), it is deleted, and also when the install is undone, so the home stays as it was. If skillhub
  was cut off while preparing or deleting that copy, and there is no pending operation, whatever is left
  in `staging/` belongs to no one: `skillhub recover` deletes it and says it removed incomplete
  leftovers, and the next install deletes it too. While there is a pending operation, `staging/` is not
  touched.
- **Your global skills on another machine.** Bring the global lock of `npx skills` from the other
  computer (`~/.agents/.skill-lock.json`) and run
  `skillhub skills install --from-lock ~/copy/.skill-lock.json --dry-run`. That lock is **not trusted**:
  it must be a regular file of at most 1 MiB, 200 entries and version 3; its URLs and entries are never
  copied, and every skill is downloaded and reviewed again. skillhub lists each entry with its source and
  what happens to it here (installable, already installed, different source, disabled, pins a ref, not
  installable and why). Without `--skill`, the GitHub skills missing here are chosen; website ones are
  installed only if you ask with `--skill <name>`. The review shows, for each skill, its version, whether it is
  the same as on the other machine or changed since, its risk and what it brings, and the agents it will
  reach; with `--dry-run` it also shows all the content that would be installed. One
  confirmation covers the whole batch (at most 25), `history`, `undo` and `recover` treat it as one
  operation, and without a terminal it needs `--yes --plan <id>`. `--recorded` installs the recorded
  version when the lock keeps the commit (a lock written by `npx skills` may not); the lock
  chooses that commit and it may come from a fork, so read the content. If some skills cannot be
  prepared, they are listed with the reason, the others go on and the command ends with `2`; if none can,
  nothing changes. `--json` writes the list, what was prepared, what failed (with a stable code), the plan
  and its identifier; it needs `--dry-run` or `--yes --plan <id>`.
- **The same in the TUI.** In Install (3), type the path of that lock in the source field: only what
  starts with `/`, `~/`, `./` or `../` is read as a lock; anything else is a source, as before. The
  list comes with the same marks as the command; `space` marks or unmarks an installable row (at most
  25), the focused row says why it cannot be installed, and `v` switches between the current version
  and the recorded one. `enter` prepares (`esc` cancels). The review shows each skill's version,
  comparison, risk and capabilities, `enter` shows its whole content, `i` chooses the agents, and one
  confirmation installs the batch. `z` undoes it whole, and History says how many skills and which.
  Leaving the steps or quitting deletes the prepared copies.
- **Installing from a website.** The source is shown as “website uizze.sh (not GitHub)”. skillhub looks
  for the index where `npx skills` 1.9.0 looks for it: `/.well-known/agent-skills/index.json` and then
  `/.well-known/skills/index.json`; if the URL has a path, only under that path, never at the root of
  the site. It accepts the old index (`files[]`) and the one from version 0.2.0 (`url` and `digest`,
  which is verified); a skill published as a compressed archive is not installed. It is read only over
  `https`, with `curl`, without following redirects, and only files from the same site and under the
  given address, with simple paths (no `..`, absolute paths, control characters or backslashes). Limits:
  500 files, 8 MiB per file and 32 MiB in total. The review, the labels, the diff, the plan, the approval
  tied to the plan, the undo and `recover` are the same as for GitHub. The lock entry is the one
  `npx skills` 1.9.0 writes (`sourceType: "well-known"`, `sourceBaseUrl` and `wellKnownDigest`, with no
  `ref`). `skillhub check` also checks these skills against their website; reviewing, applying, skipping,
  undoing and `recover` work as for GitHub. A website publishes no commits, so skillhub shows the
  website instead and you approve exactly the content shown. A skill you edited shows one diff, from
  your folder to what the website publishes. A skill whose lock entry lacks a valid digest or the
  website address cannot be checked and says so; removing it and installing it again fixes that.
- **Empty folders of its own.** No operation leaves `~/.agents/.skillhub/disabled` or `~/.agents/.skillhub`
  empty: when you enable the last disabled skill, for example, they are removed. A folder that is not
  skillhub's, or that has something in it, is never removed, and if you turned one of those folders into
  a symbolic link or a file, it is left as it is.
- **Reload.** The list “Afterwards, reload the skills in:” includes every agent that reads the directory
  that changes (OpenCode, for example, also reads the Claude Code skills directory) and never fewer than
  the plan shows. `adopt-off` counts among its destinations the agents whose links it removes, such as
  Claude Code, because of the links in its own `OFF/` folder.
- **Disable** removes the links of the skill, stores its folder apart, in
  `~/.agents/.skillhub/disabled`, and also its lock entry, so `npx skills update` does not reinstall it.
  An agent that has a copy of its own keeps seeing it, and the plan warns about it.
- **Enable with a disabled neighbor.** The lock entries go back to their position in the reverse order
  from the one they left in. If a neighbor is still disabled, `enable` refuses and names the skill that
  has to be enabled first.
- **Remove** leaves everything in a backup copy reversible with `undo`. It accepts a global skill of the
  store (enabled or disabled), an independent global folder in the skills directory of a configured
  agent or disabled by hand in `~/.agents/skills/OFF/`, or a real folder directly in `.agents/skills` or
  `.claude/skills` of the project from which you opened skillhub, selecting it by its exact identifier
  (`dir:<path>`, `lock:<name>`, `parked:<key>`, `project:.agents/skills/<name>` or
  `project:.claude/skills/<name>`). The confirmation shows the exact paths, removes only the safe links of
  its own and the chosen folder, and does not alter lock entries, global namesakes or copies in other
  scopes. When removing a real folder of the current project, it also removes the direct symbolic links
  of the same project that point to that folder so as not to leave broken links (without touching links
  that point elsewhere), and `undo` (or `z` in the TUI) restores both the folder and those links with
  their exact target. It rejects arbitrary paths, roots or symbolically linked copies (choosing a link
  directly is still rejected), other projects (parent or neighbor), provider or profile copies, and git
  clones (or folders with `.git`). To undo or recover a project operation, you must reopen skillhub in
  that same project. If the removal completed but marking its pending updates as superseded failed, it is
  reported as a success with a warning. Removing a disabled skill without a folder (an entry stored apart
  with the `park_entry` repair) discards only its record; the plan says so with “No folder”.
- **Doctor** only reads. `doctor fix` applies the only repair the finding admits; if it admits several,
  it lists them and asks you to choose one with `--repair`, and if it admits none, it explains why (for
  example, the gentle-ai copies are only reported). `<finding>` is the identifier that `skillhub doctor`
  shows. To merge copies that differ (the `adopt` repair), `--canonical <path>` chooses the copy that is
  kept.
- **Reinstall** a lock entry without a folder: `skillhub doctor fix <finding> --repair reinstall`. It
  shows the same review as `skills install` of the source that the entry records on GitHub and then a
  plan that removes that entry and adds it again with the reviewed tree, along with the folder and the
  links. `--to` chooses the destinations, as in install, and is only accepted with this repair; in the
  same way, `--canonical` is only accepted with `adopt`. It is approved like an install (the identifier
  ends in `@<milliseconds>`) and is undone with `skillhub undo v2:reinstall --to <snapshot>`. It refuses
  if the lock no longer has the entry, if the entry pins a `ref` (skillhub never removes a `ref`) or if
  it records another source; an entry that does not come from GitHub cannot be reinstalled.
- **A skill missing from the project:** inside a project, `skillhub doctor` also lists the skills its
  `skills-lock.json` records and whose folder is not in `.agents/skills` or `.claude/skills`
  (`missing_in_project:<name>`; in the TUI, the row says "Missing from the project", in the themed
  view and in Health). It only reports what it read: a folder it cannot read is not "missing". Repair
  it with `skillhub doctor fix missing_in_project:<name> --repair install_in_project`, which shows the
  review of the skill on GitHub, at the commit the lock records, and then the plan; or with
  `--repair copy_from_global`, offered only when one of your global skills has the same origin and the
  same content as the lock, which copies it without the network. Neither writes the lock or a `ref`.
  If the plan has warnings (the lock records no commit, so the tip of the repository is installed, or
  the downloaded content no longer matches the `computedHash` the lock records), it runs only with
  `--approve-warnings` (in the TUI, with `a`). In the TUI, on the row of a missing skill, `i` installs it from GitHub and `b` copies it from your globals (when they match). It is undone with `skillhub undo v2:restore-missing`:
  the folder goes and the lock entry stays. Only skills of GitHub are reinstalled; any other origin
  is reported with its reason and no action.
- **Linked dotfiles.** If a configuration directory, such as `~/.claude`, is a symbolic link (for
  example, managed with stow), the links that `link`, `install` and the repairs create are relative to
  its real path, as `npx skills` writes them, and therefore they resolve.

### Context weight and similar skills

- **Context weight** (`skills list --sort weight`, `skills weight [--agent <id>] [--json]`): estimates
  what each agent always loads from your global skills (`tokens ≈ characters / 4`, always marked `≈`).
  It uses documented rules for Claude Code, Codex and Gemini CLI, and the general rule (marked
  “unconfirmed”) for the rest. Ignored skills count (and are noted), project skills appear in a separate
  subtotal, and provider skills are not measured. Agents are not added together, nor are full `SKILL.md`
  files. An unknown weight is `null` in JSON, never `0`.
- **Similar skills** (`skills similar [--json]`): lists pairs of global skills whose name and
  description are about the same thing and that some agent sees at once, with the shared words. It is
  information only and never proposes removing anything. Because it relies on text rules, it would
  rather miss pairs (especially across languages) than raise false alarms.

### Search skills.sh

- `skills search` and `skills popular` install nothing. To install a result use
  `skillhub skills install <source>`, with the usual review, plan and undo: `owner/repo@skill` for
  GitHub, or `https://site@skill` for a result from a website that publishes
  `/.well-known/agent-skills/` (for example `https://uizze.sh@ui-taste`), which is marked as “website
  (not GitHub)”. A result that the install does not support is marked as not installable.
- “Popular” is not the official skills.sh ranking, which requires a credential: it is built from the
  fixed searches of each theme in the list of themes (for example, `media`: `video`, `image` and
  `audio`), without repeats and sorted by installs. `skills popular --theme <id>` shows only those of one
  theme (the ids are in `skills popular --help`); without `--theme`, those of all of them. `Other` has no
  popular ones. Each query can update the cache of its own, `catalog.json`; it never touches your skills
  folders, the locks or the project.
- `--limit` goes from 1 to 100; by default, 20 in `search` and 30 in `popular`.
- The results are kept for an hour in the cache; `--refresh` queries again. If skills.sh does not
  respond and there are saved results, they are used with a warning.
- It requires `curl`. `SKILLS_API_URL` changes the address of the catalog (`https` only).

### Copy skills into a project

`skillhub project copy` and, in the interface, `p` on tab **3 Install** (only inside a project) bring skills
from another project, or from your global skills, into the current project, which is the folder you run
skillhub from. Nothing is copied until you approve the plan.

- **The origin** is the path of another project (`~/…` and relative paths work) or `global`. In the
  interface, `tab` switches between typing a project and your global skills. The origin is never changed.
- **What to copy.** `--theme <id>` copies every skill of a theme (the ids are listed in `skillhub project copy --help`, and an unknown one is refused with the list)
  and `--skill <name>` one by name; both can be repeated. Without either, the command only lists what the
  origin offers, by theme, and marks the ones that are already in this project. In the interface the
  skills are grouped by theme: `space` marks a skill or, on a theme, all of its skills, and `enter` shows
  the plan.
- **A skill that is already in the project** (a folder in `.agents/skills` or `.claude/skills`, or an entry
  with that name, or the name `npx skills` would give it, in `skills-lock.json`) shows “already in this project” and cannot be marked. Copying
  never replaces anything.
- **Real files.** If the origin holds a link (for example a global skill in the store), its files are
  copied, never a link that points outside the project, so the repository can carry them alone.
- **Where they land**, as `npx skills add` leaves them: the folder in `.agents/skills`, the link in
  `.claude/skills` and, when the skill has a known origin, its entry in `skills-lock.json` (never with a
  `ref`). If the project already uses the opposite layout throughout, that one is followed. The skills
  folders of other agents are not linked: the plan says so.
- **Entries of special origins.** A skill that came from `local`, `node_modules` or `via` is copied
  without a lock entry. One that came from a website (`well-known`) or a download is copied with its entry
  only if its origin is complete and its files still match the hash it recorded; otherwise only the files
  are copied, and the plan says that the lock cannot restore it. A copy you changed after installing it
  (its hash no longer matches) is copied without an entry too, with a warning.
- **From the global skills,** a skill that is in the global lock keeps its source and path; its `ref`, if
  it has one, is not copied. Skills inside git clones are not offered, because skillhub does not run git
  (not even to read a clone): they are listed as “could not be read”.
- **Approval and undo** are those of every operation: `--dry-run` only shows the plan, an interactive run
  asks, and `--yes --plan <id>` approves a plan you already saw. It is undone with
  `skillhub undo v2:copy --to <snapshot>`, which removes only what was copied and leaves alone a copy you
  changed afterwards. The global lock is never touched, and skillhub never runs git in the project:
  committing the skills is up to you.

### The interactive interface

- **Four tabs:** 1 Skills, 2 Updates, 3 Install and 4 Health; `tab` cycles through them. In parentheses,
  how many skills there are, how many updates are pending and how many problems can be repaired. `h`
  opens the History and `c` the Settings from any tab; `esc` goes back. `r` checks for updates,
  `ctrl+r` or `f5` reloads the local inventory from disk and `q` quits.
- **Keys:** they are all lowercase letters. If Caps Lock is on, the capital letter does the same, but it
  is never shown; what you type in a filter or in a field keeps its capitals. No letter has two meanings
  in the same tab. Lists move with the arrows, PgUp, PgDn, `home` and `end`. The bottom line always shows
  the keys of the tab and of the current row; `?` opens the help of the tab.
- **Skills:** at the top, a summary (“17 skills · 12 enabled · 5 disabled · 2 with update · 3 with
  problems”, plus “· 2 ignored” when you ignore any). On the left, the global skills and those of the
  current project, each group organized by theme (the default view; see below), with an icon per row (`●`
  enabled, `↑` with an update, `○` disabled, `⚠` with problems, `-` ignored); on the right, the skill panel:
  first what it is for, its theme and its technologies; then its situation and the recommended step, the
  agents that really see it, its source and the actions it admits; at the end, the complete original
  description. The panel only offers actions that the app can plan for that row; the skills managed by a
  provider or plugin (such as a Claude Code plugin or `gentle-ai`) show the `provider` label and say who
  manages them and which surface to go to, and when they belong to a confirmed provider they allow removing
  them with `e`, showing an explicit warning before confirming (for plugins or provider skills installed as
  a Git clone, it removes the whole folder of the clone reversibly, saying which skills it includes). `/`
  searches, `f` filters by status (all, enabled, disabled, with problems, with update, ignored, similar)
  and `g` shows only what an agent sees (“What Claude Code sees”), along with its estimated
  always-loaded weight. `y` toggles sorting by estimated context weight, and when a global skill
  overlaps another the panel shows “Similar to: …” with the reason. Below 100 columns, the panel goes
  under the list.
- **Skills by theme:** the Skills tab opens grouped by theme, without you having to classify anything. The
  global ones come first (“── Global (14) ──”) and then, inside a project, its own (“── Current project (3)
  ──”), each section with its own themes; the number counts skills, so one with two themes counts once, and
  a section without skills is not shown. Each theme heading (`▾ Testing (4)`) says how many skills it has in
  that section, the themes with the most skills come first (on a tie, in alphabetical order) and “Other” is
  always last. Each row shows its icon, the name and what it is for. A skill with two themes appears in
  both: it is the same skill, so any action (remove, disable, choose agents…) done from one of the two
  places is seen in both and plans exactly the same as from the flat list. `space` or `enter` on a heading
  folds or unfolds its theme only in that section (`←` folds the theme of the row and `→` unfolds it; all
  start unfolded and the folding is not saved on exit). `/`, `f` and `g` filter inside each theme and hide
  the themes that end up empty. `w` toggles between this view and the earlier flat list, with the same two
  sections. (`w` was chosen because `v` already opens the skill's `SKILL.md`.) `t` on a skill opens its
  theme checkboxes (“Which themes does it belong to?”): `↑/↓` choose, `space` marks, `enter` saves (nothing
  is saved without at least one theme), `a` goes back to the automatic themes and `esc` cancels. A corrected
  skill carries a `✎` mark next to its name and its panel says “Classification: corrected by you”, with
  “(may be out of date)” if its content changed. Saving only writes `insights.json`; it touches no skill
  folder or lock.
- **Skills keys:** `d` disable, `a` enable, `e` remove (available for store skills, disabled ones, ones in
  `OFF/`, independent global folders of an agent that are not git clones, real copies and Git clones of
  confirmed providers with an explicit warning and reversible backup, real folders directly in
  `.agents/skills` or `.claude/skills` of the current project and rows of the “ignored” filter, keeping
  the `ignore` list in `settings.toml`), `l` choose which agents it is in (checkboxes: space marks,
  `enter` confirms; each link that changes is a plan with its own confirmation), `o` really disable it
  (a skill turned off by hand in `OFF/` that some agents still see: it adopts all the ones in `OFF/` in
  a single plan and names them), `p` fix its broken link with the Health repair, `x` ignore (it hides it
  from skillhub; your agents keep using it). With the “ignored” filter, `x` stops ignoring the chosen
  skill and it appears again in Skills. Ignoring or ceasing to ignore only changes `settings.toml`; it
  never touches the skill's files.
- **Confirmations:** they start with a question (“Disable agent-browser?”) and a few lines in plain
  words: what is going to happen, in which agents, what is not lost, how it is undone and what has to be
  reloaded. Below, `[y] Yes  [n] No  [v] Show details`: `v` shows the technical detail (paths, steps,
  lock and plan identifier), the same one the command line prints. Each action is applied only when you
  confirm with `y` (or `enter`) and approves exactly that plan; if the plan changed while you were
  looking at it, the new one is shown and it asks again. While an operation runs, no other writing key
  acts.
- **Undo:** after applying something, the status line says “Done: … [z] undo”; `z` opens its undo, with
  a summary and confirmation. In the History, each line reads in plain words (“You disabled
  agent-browser — 2 hours ago — can be undone [u]”) and `u` undoes that operation.
- **Updates:** each update carries a risk indicator with its consequence: `● low` (changes only text,
  that is, the instructions the agent reads), `▲ medium` (scripts, binaries or an edit of yours) and
  `◆ review` (execute permissions or suspicious text). `enter` shows the capabilities and changes, `a` applies this
  one, `o` skips this version and `t` applies all of them, one by one and without the ones modified by
  you or the blocked ones.
- **Install:** it shows the popular skills of skills.sh when you open the tab. Press `t` to see the Top
  of a theme (each press moves to the next one and, after the last, goes back to all), `/` to search,
  `esc` to go back to the popular ones of the theme or `u` to reload the catalog. The card shows the
  source, the installs and whether the skill is already installed or could be a duplicate. With `enter`
  you choose a result to review. You can also press `o` and type a GitHub source (`owner/repo…`) or a
  website one (`https://site[/path][@skill]`), even if the catalog is not available. Both from the
  catalog and from a typed source, you first review the content and its changes, then choose the agents
  with checkboxes and it is only installed if you confirm the plan. Inside a project, `p` opens “Copy
  skills into this project” (see Copy skills into a project).
- **Health:** the findings are grouped by skill; the ones with no associated skill appear apart. Each
  finding explains the problem and, when it applies, proposes a repair. The gentle-ai copies are
  summarized in a single line, because skillhub does not touch them. `enter` shows how to repair the
  chosen finding. With two skills with the same name, `m` compares their paths, the agents that see them
  and the differences between files, without modifying anything. The same shortcut appears in the card
  of the skill when there is another with the same name; `esc` goes back to the previous view.
- **Settings:** each setting carries a line that says what it does. In “Ignored”, `enter` opens a
  checkbox per ignored skill, all marked: uncheck the ones you want to see again and confirm with
  `enter`. A name on the list that no longer matches any skill also appears, so that you can remove it.
- The colors adapt to a light or dark background and disappear with `NO_COLOR`; the icons say the same
  without them.

### Settings

They are in `~/.config/skillhub/settings.toml` (or under `XDG_CONFIG_HOME`). They are changed with
`skillhub settings set <key> <value>` or from the interface Settings (`c`):

| Key | Default | What it does |
|---|---|---|
| `check_interval` | `1h` | How often the background review looks for updates; the minimum is `15m` |
| `notifications` | `true` | `false` silences all notifications |
| `ignore` | empty | Names or `id`s that the inventory leaves out, separated by commas in `settings set` |
| `language` | from the environment | Interface language: `es`, `en` or `auto`. With no setting, an `LC_ALL`, `LC_MESSAGES` or `LANG` (the first one that is not empty) that starts with `es` chooses Spanish and any other value, or none, chooses English. `auto` removes the setting. |
| `ai_base_url` | empty (AI off) | Base address of an OpenAI-compatible API for the optional AI summary: `https://…`, or `http://` only to `127.0.0.1` or `[::1]` (no `localhost`, no credentials in the address). An empty value removes it |
| `ai_model` | empty (AI off) | The model id; without `ai_base_url` and `ai_model` nothing is sent and no process runs |
| `ai_key_env` | empty | The name of the environment variable that holds the API key (a local model does not need it); never the key itself. `settings show` shows this name, never the key |

### Background review

The background review looks for updates with the app closed, on GitHub and on the websites your
skills were installed from, prepares them and notifies you with a
desktop notification when a new update appears, when a check starts failing or when there is an
interrupted operation. A list of pending updates with no changes is not announced again. It never
applies anything.

**Turning it on is an action of yours**: no other command or the installation turns it on. When you
want, run:

```bash
skillhub background enable
```

This writes `skillhub-check.service` and `skillhub-check.timer` in your systemd user directory
(`~/.config/systemd/user`), pointing to the path of the binary that ran it, and turns on the timer.
The timer fires shortly after you log in and every 15 minutes, and runs
`skillhub check --if-due --notify`, which only checks when `check_interval` has already passed since the
last successful check. Changing the interval never rewrites the units. `skillhub background status`
shows its status and `skillhub background disable` turns it off and deletes the units. If you move the
binary, run `enable` again.

### skillhub's state and older binaries

skillhub saves its state in `~/.local/state/skillhub/state.json` (or under `XDG_STATE_HOME`). Version 2
of that file adds the managed skills, the disabled ones and the preferred destinations.

- **Migration.** skillhub reads a version 1 `state.json` as it is. The first time it writes it, it
  first leaves an identical copy in `state.v1.json`, in the same directory, and then writes version 2.
  The candidates, the skips, the results of each check, the notification marks and the history
  (`journal.jsonl`) are kept. If `state.v1.json` already exists, it is never overwritten.
- **Migration on hold.** If the version 1 `state.json` records an interrupted operation, the migration
  waits: skillhub keeps writing it as version 1 until `skillhub recover` resolves that operation, so an
  older binary can also recover it.
- **Older binaries.** A version 1 binary refuses to read a version 2 `state.json` and ends with an error
  before writing anything, so it cannot spoil it. If the background review was left pointing to an older
  binary, its checks will fail without touching anything: install the new one at the same path or run
  `skillhub background enable` again. To go back to version 1, restore `state.v1.json` as `state.json`;
  what was done afterwards with version 2 is not in that copy.

## Run the tests

```bash
go test ./...
go vet ./...
```

The tests are hermetic: each package points `HOME` and the `XDG_*` variables to a temporary directory,
rejects any path inside your real home and replaces `gh`, `git`, `npx` and other tools with versions
that fail, so no test touches your skills or the network. The tests against real tools are optional and
sit behind a build tag: `-tags network` for `gh` and `curl`, and `-tags realgit` for `git`. The version 2
acceptance matrix always runs its fast path (a few seconds); with
`go test -tags acceptance ./internal/entrypoints/cli/` it also causes a crash and a failure in each
write of each step, followed by two `recover` runs (several minutes).
