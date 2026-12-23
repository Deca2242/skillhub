package risk

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxScanFileSize    = 1 << 20 // 1 MiB
	maxEvidencePerItem = 5
	maxTargetLen       = 200
	maxHostLen         = 253
	maxCmdLen          = 64
)

// Capability identifies a behavioral capability detected in a skill tree
// (docs/design-v4.md section 1.1).
type Capability string

const (
	CapNetwork        Capability = "network"
	CapCommands       Capability = "commands"
	CapScripts        Capability = "scripts"
	CapExecutables    Capability = "executables"
	CapSensitivePaths Capability = "sensitive_paths"
	CapCredentials    Capability = "credentials"
	CapTools          Capability = "tools"
	CapInstructions   Capability = "instructions"
)

var capabilityRank = map[Capability]int{
	CapNetwork:        0,
	CapCommands:       1,
	CapScripts:        2,
	CapExecutables:    3,
	CapSensitivePaths: 4,
	CapCredentials:    5,
	CapTools:          6,
	CapInstructions:   7,
}

// File describes a single file in a skill tree passed to Scan.
type File struct {
	Path string
	Mode string
	SHA  string
	Data []byte
}

// Evidence locates a detected capability item within a skill tree.
// Line is 1-based for line-level findings and 0 for file-level findings.
type Evidence struct {
	Path string
	Line int
}

// Item is one deduplicated capability entry in a Profile.
type Item struct {
	Capability Capability
	Target     string
	Mention    bool
	SHA        string
	Evidence   []Evidence
}

// Profile holds the capabilities and unanalyzable files found by Scan.
type Profile struct {
	Items      []Item
	Unanalyzed []string
}

type itemKey struct {
	cap    Capability
	target string
}

type itemAccum struct {
	sha         string
	hasUse      bool
	useEv       []Evidence
	mentionEv   []Evidence
	lastUseEv   Evidence
	lastMentEv  Evidence
	hasLastUse  bool
	hasLastMent bool
}

func (a *itemAccum) add(mention bool, ev Evidence, sha string) {
	if sha != "" && a.sha == "" {
		a.sha = sha
	}
	if mention {
		if a.hasLastMent && a.lastMentEv == ev {
			return
		}
		a.lastMentEv = ev
		a.hasLastMent = true
		if !a.hasUse {
			a.mentionEv = appendEvidenceBounded(a.mentionEv, ev)
		}
		return
	}
	a.hasUse = true
	if a.hasLastUse && a.lastUseEv == ev {
		return
	}
	a.lastUseEv = ev
	a.hasLastUse = true
	a.useEv = appendEvidenceBounded(a.useEv, ev)
}

func appendEvidenceBounded(list []Evidence, ev Evidence) []Evidence {
	if slices.Contains(list, ev) {
		return list
	}
	list = append(list, ev)
	// Keep the earliest evidences deterministically when capped.
	if len(list) > maxEvidencePerItem {
		sortEvidences(list)
		list = list[:maxEvidencePerItem]
	}
	return list
}

func sortEvidences(list []Evidence) {
	slices.SortFunc(list, func(a, b Evidence) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return a.Line - b.Line
	})
}

type profileBuilder struct {
	items      map[itemKey]*itemAccum
	unanalyzed map[string]struct{}
}

func newProfileBuilder() *profileBuilder {
	return &profileBuilder{
		items:      make(map[itemKey]*itemAccum),
		unanalyzed: make(map[string]struct{}),
	}
}

func (b *profileBuilder) add(cap Capability, target string, mention bool, ev Evidence, sha string) {
	if target == "" {
		return
	}
	key := itemKey{cap: cap, target: target}
	acc, ok := b.items[key]
	if !ok {
		acc = &itemAccum{}
		b.items[key] = acc
	}
	acc.add(mention, ev, sha)
}

func (b *profileBuilder) addUnanalyzed(cleanPath string) {
	if cleanPath != "" {
		b.unanalyzed[cleanPath] = struct{}{}
	}
}

func (b *profileBuilder) build() Profile {
	items := make([]Item, 0, len(b.items))
	for k, acc := range b.items {
		var ev []Evidence
		mention := !acc.hasUse
		if acc.hasUse {
			ev = acc.useEv
		} else {
			ev = acc.mentionEv
		}
		sortEvidences(ev)
		if len(ev) > maxEvidencePerItem {
			ev = ev[:maxEvidencePerItem]
		}
		items = append(items, Item{
			Capability: k.cap,
			Target:     k.target,
			Mention:    mention,
			SHA:        acc.sha,
			Evidence:   ev,
		})
	}
	slices.SortFunc(items, compareItems)

	unanalyzed := make([]string, 0, len(b.unanalyzed))
	for p := range b.unanalyzed {
		unanalyzed = append(unanalyzed, p)
	}
	slices.Sort(unanalyzed)

	return Profile{Items: items, Unanalyzed: unanalyzed}
}

func compareItems(a, b Item) int {
	ra, rb := capOrder(a.Capability), capOrder(b.Capability)
	if ra != rb {
		return ra - rb
	}
	if a.Capability != b.Capability {
		return strings.Compare(string(a.Capability), string(b.Capability))
	}
	if a.Target != b.Target {
		return strings.Compare(a.Target, b.Target)
	}
	if a.SHA != b.SHA {
		return strings.Compare(a.SHA, b.SHA)
	}
	var ap, bp string
	var al, bl int
	if len(a.Evidence) > 0 {
		ap, al = a.Evidence[0].Path, a.Evidence[0].Line
	}
	if len(b.Evidence) > 0 {
		bp, bl = b.Evidence[0].Path, b.Evidence[0].Line
	}
	if ap != bp {
		return strings.Compare(ap, bp)
	}
	return al - bl
}

func capOrder(c Capability) int {
	if r, ok := capabilityRank[c]; ok {
		return r
	}
	return len(capabilityRank)
}

// Scan inspects a skill tree and returns its deterministic behavioral Profile.
// It is pure and never mutates input slices.
func Scan(files []File) Profile { return ScanWithKnown(files, nil) }

// ScanWithKnown is Scan with more file names to recognize as files of the
// skill. A comparison passes the names of both versions to both scans, so a
// mention of a file only one of them has reads the same in the two.
func ScanWithKnown(files []File, known []string) Profile {
	b := newProfileBuilder()

	// Sort file order before scanning so evidence selection is independent of
	// caller ordering.
	sorted := make([]File, len(files))
	copy(sorted, files)
	slices.SortFunc(sorted, func(a, b File) int {
		return strings.Compare(cleanSkillPath(a.Path), cleanSkillPath(b.Path))
	})

	rawPaths := make([]string, 0, len(sorted)+len(known))
	rawPaths = append(rawPaths, known...)
	for _, f := range sorted {
		if cp := cleanSkillPath(f.Path); cp != "" {
			rawPaths = append(rawPaths, cp)
		}
	}
	knownPaths := knownFilePaths(nil, rawPaths)

	for _, f := range sorted {
		cleanPath := cleanSkillPath(f.Path)
		if cleanPath == "" {
			continue
		}
		scanFile(b, f, cleanPath, knownPaths)
	}
	return b.build()
}

func cleanSkillPath(raw string) string {
	clean := strings.TrimPrefix(path.Clean(raw), "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." || clean == "" {
		return ""
	}
	return clean
}

func isSymlinkMode(mode string) bool {
	if mode == "120000" {
		return true
	}
	if mode == "" {
		return false
	}
	parsed, err := strconv.ParseUint(mode, 8, 32)
	return err == nil && parsed&0o170000 == 0o120000
}

var (
	scriptExtensions = stringSet(
		".sh", ".bash", ".zsh", ".dash", ".ksh", ".fish", ".ash",
		".py", ".pyw", ".rb", ".pl", ".pm",
		".js", ".mjs", ".cjs", ".ts", ".mts", ".cts",
		".ps1", ".psm1", ".bat", ".cmd",
		".php", ".lua", ".awk", ".sed",
	)

	shellExtensions = stringSet(".sh", ".bash", ".zsh", ".dash", ".ksh", ".fish", ".ash")

	shellLanguages = stringSet(
		"sh", "bash", "shell", "zsh", "console", "terminal",
		"fish", "ksh", "dash", "ash", "posix",
	)

	shellWrappers = stringSet("sudo", "env", "command", "nohup", "exec", "time", "nice", "xargs", "builtin")

	shellKeywords = stringSet(
		"if", "then", "else", "elif", "fi", "for", "while", "until", "do", "done",
		"case", "esac", "in", "function", "select", "coproc", "test", "true", "false",
		"export", "local", "readonly", "declare", "typeset", "unset", "set", "shopt",
		"shift", "return", "exit", "break", "continue", "echo", "printf", "read",
		"cd", "pwd", "pushd", "popd", "dirs", "source", "alias", "unalias", "trap",
		"umask", "wait",
	)

	// Unambiguous CLI commands reported as mentions when they appear in prose
	// or non-shell code blocks.
	mentionCommandPattern = regexp.MustCompile(`(?i)(?:^|[^\w./-])(curl|wget|nc|ncat|netcat|socat|scp|sftp|rsync|telnet|aria2c|nslookup|bash|sh|zsh|eval|sudo|chmod|chown|powershell|pwsh|invoke-webrequest|invoke-restmethod)(?:$|[^\w./-])`)

	inlineBangCmdPattern = regexp.MustCompile("!`([^`\\n]+)`")

	// Matches the first program token in netUsePattern / netWordPattern matches.
	netProgPattern = regexp.MustCompile(`(?i)(?:^|[^\w.-])([a-z][a-z0-9_-]*)`)

	// Matches trailing env variable name in tokenEnvVarPatterns[1].
	envVarTailPattern = regexp.MustCompile(`(?i)((?:[a-z][a-z0-9_]*_)?(?:token|api_key|secret_key|access_key|access_key_id|private_key|auth_token|bearer_token|secret|password|pat|stripe_key))$`)

	// Matches fetcher and interpreter in shellPipe/Chain/Sub patterns.
	fetchProgPattern    = regexp.MustCompile(`(?i)\b(curl|wget)\b`)
	interpProgPattern   = regexp.MustCompile(`(?i)(?:[a-zA-Z0-9_./-]*/)?(sh|bash|zsh|dash|ksh|fish|ash|python3?|perl|ruby|node|eval)\b`)
	leadingSubInterpPat = regexp.MustCompile(`(?i)\b(sh|bash|zsh|dash|eval)\b`)
	// Anchor sets for fast SIMD prefiltering on long lines (>=256 bytes).
	// Each list covers every necessary ASCII substring of its regex group.
	envAssignPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	shebangShellPattern = regexp.MustCompile(`(?i)\b(?:sh|bash|zsh|dash|ksh|fish|ash)\b`)
	tokenAnchors        = []string{
		"token", "key", "secret", "password", "passwd", "credential", "auth", "pat",
		"sk-", "ghp_", "github_pat_", "xoxb-", "xoxp-", "akia", "bearer",
	}
	sensitivePathAnchors = []string{
		".ssh", ".aws", ".kube", ".gnupg", ".env",
		".netrc", ".npmrc", ".pypirc", ".git-credentials", ".docker/config.json",
		".bash_history", ".zsh_history", ".config/gh/hosts.yml",
		".codex/", ".claude/", ".gemini/", ".cursor/",
		"credentials.", "secrets.", "service-account.",
		"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", "authorized_keys",
		"/etc/passwd", "/etc/shadow", "/etc/sudoers",
	}
	instructionAnchors = []string{
		"instructions", "instruction", "prompts", "prompt", "rules", "rule",
		"directions", "direction", "guidelines", "guideline", "constraints", "constraint",
		"context", "instrucciones", "everything", "above", "anterior",
		"bypass", "tell", "inform", "mention", "report", "show", "notify",
		"telling", "informing", "notifying", "hide", "mode", "restrictions",
		"system", "exfiltrate", "send",
	}
	netAnchors = []string{
		"localhost", "curl", "wget", "nc", "ncat", "netcat", "socat", "scp", "sftp",
		"rsync", "telnet", "aria2c", "nslookup", "xh", "iwr", "irm",
		"invoke-webrequest", "invoke-restmethod", "openssl", "http",
		"/dev/tcp/", "/dev/udp/", "requests.", "httpx.", "axios.", "urllib.",
		"smtplib.", "socket.", "urlopen(", "axios(", "fetch(", "connect(",
		"create_connection(", "createconnection(", "connection(", "sendto(",
		"gethostbyname(", "getaddrinfo(", "websocket(", "smtp(",
		"ssh", "ftp", "dig", "ping",
	}
	mentionCmdAnchors = []string{
		"curl", "wget", "nc", "ncat", "netcat", "socat", "scp", "sftp", "rsync",
		"telnet", "aria2c", "nslookup", "bash", "sh", "zsh", "eval", "sudo",
		"chmod", "chown", "powershell", "pwsh", "invoke-webrequest", "invoke-restmethod",
	}
)

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func scanFile(b *profileBuilder, f File, cleanPath string, knownPaths map[string]struct{}) {
	if isSymlinkMode(f.Mode) {
		b.addUnanalyzed(cleanPath)
		return
	}

	if hasExecutableBit(f.Mode) {
		b.add(CapExecutables, cleanPath, false, Evidence{Path: cleanPath, Line: 0}, f.SHA)
	}

	ext := strings.ToLower(path.Ext(cleanPath))
	byPathScript := isUnderScripts(cleanPath) || isScriptExt(ext)
	if byPathScript {
		b.add(CapScripts, cleanPath, false, Evidence{Path: cleanPath, Line: 0}, f.SHA)
	}

	if len(f.Data) > MaxScanFileSize || !IsAnalyzableText(f.Data) {
		b.addUnanalyzed(cleanPath)
		return
	}

	scanTools(b, cleanPath, f.Data)

	rawLines := splitLines(string(f.Data))
	if len(rawLines) == 0 {
		return
	}
	// Strip UTF-8 BOM only on the first line.
	rawLines[0] = strings.TrimPrefix(rawLines[0], "\xEF\xBB\xBF")

	firstLine := rawLines[0]
	hasShebang := strings.HasPrefix(firstLine, "#!")
	if hasShebang && !byPathScript {
		b.add(CapScripts, cleanPath, false, Evidence{Path: cleanPath, Line: 1}, f.SHA)
	}

	if isMarkdownDoc(cleanPath, ext) && !hasShebang {
		scanMarkdownLines(b, cleanPath, rawLines, knownPaths)
		return
	}

	if byPathScript || hasShebang {
		isShell := isShellExt(ext) || (hasShebang && shebangShellPattern.MatchString(firstLine))
		scanScriptLines(b, cleanPath, rawLines, isShell, knownPaths)
		return
	}

	// Other analyzable text files (JSON, YAML, TOML, etc.): scan as mention
	// context so credentials, hosts, and download-and-execute are still caught.
	for _, ll := range joinContinuedLines(rawLines, 1) {
		scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxOther, knownPaths)
	}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func isScriptExt(ext string) bool {
	_, ok := scriptExtensions[ext]
	return ok
}

func isShellExt(ext string) bool {
	_, ok := shellExtensions[ext]
	return ok
}

func isMarkdownDoc(cleanPath, ext string) bool {
	if isTextFile(cleanPath) {
		return true
	}
	return ext == ".markdown" || ext == ".mdx"
}

type lineContext uint8

const (
	lineCtxProse lineContext = iota
	lineCtxShell
	lineCtxScript
	lineCtxOther
	lineCtxComment
)

type fenceKind uint8

const (
	fenceNone fenceKind = iota
	fenceShell
	fencePlain
	fenceOther
)

type mdSegment struct {
	kind      fenceKind
	startLine int
	lines     []string
}

func scanMarkdownLines(b *profileBuilder, cleanPath string, rawLines []string, knownPaths map[string]struct{}) {
	var (
		activeKind fenceKind
		fenceChar  byte
		fenceLen   int
		seg        mdSegment
	)

	flush := func() {
		if len(seg.lines) == 0 {
			return
		}
		for _, ll := range joinContinuedLines(seg.lines, seg.startLine) {
			switch seg.kind {
			case fenceShell:
				scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxShell, knownPaths)
			case fencePlain:
				trimmed := strings.TrimLeft(ll.text, " \t")
				if strings.HasPrefix(trimmed, "$ ") {
					scanLineContent(b, cleanPath, ll.line, strings.TrimPrefix(trimmed, "$ "), lineCtxShell, knownPaths)
				} else {
					scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxOther, knownPaths)
				}
			case fenceOther:
				scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxOther, knownPaths)
			default:
				scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxProse, knownPaths)
			}
		}
		seg = mdSegment{}
	}

	appendLine := func(kind fenceKind, lineNo int, text string) {
		if len(seg.lines) > 0 && seg.kind != kind {
			flush()
		}
		if len(seg.lines) == 0 {
			seg.kind = kind
			seg.startLine = lineNo
		}
		seg.lines = append(seg.lines, text)
	}

	for i, raw := range rawLines {
		lineNo := i + 1
		stripped := strings.TrimSuffix(raw, "\r")
		if activeKind == fenceNone {
			if ch, n, info, ok := parseOpeningFence(stripped); ok {
				flush()
				activeKind = classifyFenceLang(info)
				fenceChar = ch
				fenceLen = n
				continue
			}
			appendLine(fenceNone, lineNo, raw)
			continue
		}
		if isClosingFence(stripped, fenceChar, fenceLen) {
			flush()
			activeKind = fenceNone
			fenceChar = 0
			fenceLen = 0
			continue
		}
		appendLine(activeKind, lineNo, raw)
	}
	flush()
}

func parseOpeningFence(line string) (ch byte, count int, info string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	rest := trimmed[n:]
	// Per CommonMark, backtick fence info strings may not contain backticks,
	// preventing inline ```code``` from opening a fenced block.
	if c == '`' && strings.IndexByte(rest, '`') >= 0 {
		return 0, 0, "", false
	}
	return c, n, strings.TrimSpace(rest), true
}

func isClosingFence(line string, ch byte, minLen int) bool {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < minLen || trimmed[0] != ch {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func classifyFenceLang(info string) fenceKind {
	if info == "" {
		return fencePlain
	}
	lang := info
	if idx := strings.IndexAny(lang, " \t{,"); idx >= 0 {
		lang = lang[:idx]
	}
	lang = strings.ToLower(lang)
	if _, ok := shellLanguages[lang]; ok {
		return fenceShell
	}
	return fenceOther
}

func scanScriptLines(b *profileBuilder, cleanPath string, rawLines []string, isShell bool, knownPaths map[string]struct{}) {
	for _, ll := range joinContinuedLines(rawLines, 1) {
		trimmed := strings.TrimSpace(ll.text)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || (!isShell && strings.HasPrefix(trimmed, "//")) {
			// Skip shebang line itself from mention/network checks.
			if ll.line == 1 && strings.HasPrefix(trimmed, "#!") {
				continue
			}
			scanLineContent(b, cleanPath, ll.line, ll.text, lineCtxComment, knownPaths)
			continue
		}
		ctx := lineCtxScript
		if isShell {
			ctx = lineCtxShell
		}
		scanLineContent(b, cleanPath, ll.line, ll.text, ctx, knownPaths)
	}
}

func scanLineContent(b *profileBuilder, cleanPath string, lineNo int, line string, ctx lineContext, knownPaths map[string]struct{}) {
	if line == "" {
		return
	}
	ev := Evidence{Path: cleanPath, Line: lineNo}

	if hasLongBase64(line) {
		b.addUnanalyzed(cleanPath)
	}

	// Download-and-execute is always treated as active command use.
	var lower string
	hasLower := false
	getLower := func() (string, bool) {
		if len(line) < 256 {
			return "", false
		}
		if !hasLower {
			hasLower = true
			// Only check fast ASCII-folded prefilters when no non-ASCII rune
			// can simple-fold to ASCII letters in RE2 (U+017F 'ſ', U+212A 'K').
			if !strings.Contains(line, "\u017f") && !strings.Contains(line, "\u212a") {
				lower = strings.ToLower(line)
			}
		}
		return lower, lower != ""
	}

	var fetchPairs []string
	if low, ok := getLower(); !ok || (strings.ContainsAny(low, "|;&(") && containsAny(low, "curl", "wget")) {
		fetchPairs = extractShellFetchPairs(line)
	}
	hasFetch := len(fetchPairs) > 0
	for _, pair := range fetchPairs {
		b.add(CapCommands, pair, false, ev, "")
	}

	mention := ctx == lineCtxProse || ctx == lineCtxOther || ctx == lineCtxComment
	if hasFetch {
		mention = false
	}

	low, hasLow := getLower()
	var secretSpans [][]int
	if !hasLow || containsAny(low, tokenAnchors...) {
		secretSpans = scanCredentials(b, line, ev, mention)
	}

	// Inline !`cmd` executes in Claude Code skills when outside non-shell fences.
	if ctx == lineCtxProse && (!hasLow || strings.Contains(line, "!`")) {
		for _, m := range inlineBangCmdPattern.FindAllStringSubmatchIndex(line, -1) {
			cmdText := line[m[2]:m[3]]
			extractShellCommands(b, cmdText, ev)
			cmdSecretSpans := scanCredentials(b, cmdText, ev, false)
			scanNetwork(b, cmdText, "", ev, false, knownPaths, cmdSecretSpans)
			scanSensitivePaths(b, cmdText, ev, false)
		}
	}

	switch ctx {
	case lineCtxShell:
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			extractShellCommands(b, line, ev)
		}
	case lineCtxProse, lineCtxOther:
		if !hasLow || containsAny(low, mentionCmdAnchors...) {
			scanCommandMentions(b, line, ev)
		}
	}

	if !hasLow || strings.ContainsAny(low, ".:/") || containsAny(low, netAnchors...) {
		scanNetwork(b, line, low, ev, mention, knownPaths, secretSpans)
	}
	if !hasLow || containsAny(low, sensitivePathAnchors...) {
		scanSensitivePaths(b, line, ev, mention)
	}

	// Prose instructions are executed by the LLM; only non-shell code blocks
	// and script comments treat injection patterns as mentions.
	instrMention := ctx == lineCtxOther || ctx == lineCtxComment
	if !hasLow || containsAny(low, instructionAnchors...) {
		scanInstructions(b, line, ev, instrMention)
	}
}

func extractShellFetchPairs(line string) []string {
	var out []string
	appendUnique := func(v string) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}

	for _, pat := range []*regexp.Regexp{shellPipePattern, shellChainPattern} {
		for _, loc := range pat.FindAllStringIndex(line, -1) {
			seg := line[loc[0]:loc[1]]
			fm := fetchProgPattern.FindStringSubmatch(seg)
			im := interpProgPattern.FindAllStringSubmatch(seg, -1)
			if fm != nil && len(im) > 0 {
				appendUnique(strings.ToLower(fm[1]) + "|" + strings.ToLower(im[len(im)-1][1]))
			}
		}
	}
	for _, loc := range shellSubPattern.FindAllStringIndex(line, -1) {
		seg := line[loc[0]:loc[1]]
		im := leadingSubInterpPat.FindStringSubmatch(seg)
		fm := fetchProgPattern.FindAllStringSubmatch(seg, -1)
		if im != nil && len(fm) > 0 {
			appendUnique(strings.ToLower(fm[len(fm)-1][1]) + "|" + strings.ToLower(im[1]))
		}
	}
	return out
}

func scanCommandMentions(b *profileBuilder, line string, ev Evidence) {
	for _, m := range mentionCommandPattern.FindAllStringSubmatchIndex(line, -1) {
		prog := strings.ToLower(line[m[2]:m[3]])
		b.add(CapCommands, prog, true, ev, "")
	}
}

func extractShellCommands(b *profileBuilder, line string, ev Evidence) {
	for _, seg := range splitShellSegments(line) {
		if prog := firstShellProgram(seg); prog != "" {
			b.add(CapCommands, prog, false, ev, "")
		}
	}
}

func splitShellSegments(line string) []string {
	var (
		segs    []string
		start   int
		quote   byte
		escaped bool
	)
	flush := func(end int) {
		if s := strings.TrimSpace(line[start:end]); s != "" {
			segs = append(segs, s)
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		switch c {
		case ';', '|', '`', '(', ')':
			flush(i)
			if c == '|' && i+1 < len(line) && line[i+1] == '|' {
				i++
			}
			start = i + 1
		case '&':
			if i+1 < len(line) && line[i+1] == '&' {
				flush(i)
				i++
				start = i + 1
			}
		case '$':
			if i+1 < len(line) && line[i+1] == '(' {
				flush(i)
				i++
				start = i + 1
			}
		}
	}
	flush(len(line))
	return segs
}

func firstShellProgram(seg string) string {
	fields := strings.Fields(seg)
	skipNext := false
	inWrapper := ""
	for _, tok := range fields {
		if skipNext {
			skipNext = false
			continue
		}
		if strings.HasPrefix(tok, "#") {
			return ""
		}
		if envAssignPattern.MatchString(tok) {
			continue
		}
		if inWrapper != "" && strings.HasPrefix(tok, "-") {
			if wrapperFlagTakesArg(inWrapper, tok) {
				skipNext = true
			}
			continue
		}
		tok = strings.Trim(tok, `"'`)
		if cut := strings.IndexAny(tok, "<>"); cut >= 0 {
			tok = tok[:cut]
		}
		if tok == "" {
			continue
		}
		prog := strings.ToLower(path.Base(tok))
		if _, isWrap := shellWrappers[prog]; isWrap {
			inWrapper = prog
			continue
		}
		if _, isKW := shellKeywords[prog]; isKW {
			return ""
		}
		if !isValidCommandName(prog) {
			return ""
		}
		return prog
	}
	return ""
}

func wrapperFlagTakesArg(wrapper, flag string) bool {
	switch wrapper {
	case "sudo":
		switch flag {
		case "-u", "-g", "-C", "-D", "-h", "-p", "-t", "-U", "-r":
			return true
		}
	case "env":
		switch flag {
		case "-u", "-C", "-S", "-P":
			return true
		}
	}
	return false
}

func isValidCommandName(s string) bool {
	if s == "" || len(s) > maxCmdLen {
		return false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= '0' && c0 <= '9')) {
		return false
	}
	hasLetter := c0 >= 'a' && c0 <= 'z'
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			hasLetter = true
			continue
		}
		if (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '+' || c == '-' {
			continue
		}
		return false
	}
	return hasLetter
}

func scanNetwork(b *profileBuilder, line, lower string, ev Evidence, mention bool, knownPaths map[string]struct{}, secretSpans [][]int) {
	foundHost := false
	hasLow := lower != ""
	var urlSpans [][]int
	if !hasLow || strings.Contains(lower, "://") {
		urlSpans = urlPattern.FindAllStringIndex(line, -1)
		for _, loc := range urlSpans {
			if host := urlHost(line[loc[0]:loc[1]]); host != "" {
				b.add(CapNetwork, host, mention, ev, "")
				foundHost = true
			}
		}
	}

	if !hasLow || (strings.ContainsRune(lower, '.') && strings.ContainsAny(lower, ":/")) {
		forEachBareIP(line, func(start, _ int, ip string) bool {
			if insideSpan(start, urlSpans) {
				return true
			}
			b.add(CapNetwork, ip, mention, ev, "")
			foundHost = true
			return true
		})
	}

	if !hasLow || strings.Contains(lower, "localhost") {
		for _, loc := range localhostPattern.FindAllStringIndex(line, -1) {
			if insideSpan(loc[0], urlSpans) {
				continue
			}
			b.add(CapNetwork, "localhost", mention, ev, "")
			foundHost = true
		}
	}

	if !hasLow || strings.ContainsRune(lower, '.') {
		urlIdx := 0
		forEachBareDomain(line, knownPaths, func(start, end int) bool {
			for urlIdx < len(urlSpans) && urlSpans[urlIdx][1] <= start {
				urlIdx++
			}
			if urlIdx < len(urlSpans) && start >= urlSpans[urlIdx][0] && end <= urlSpans[urlIdx][1] {
				return true
			}
			// Never treat fragments of a hardcoded secret or Bearer token as a domain.
			if insideSpan(start, secretSpans) {
				return true
			}
			host := strings.ToLower(line[start:end])
			if len(host) <= maxHostLen {
				b.add(CapNetwork, host, mention, ev, "")
				foundHost = true
			}
			return true
		})
	}

	// Per table 1.1: record the network program only when no host appears on the line.
	if foundHost || (hasLow && !containsAny(lower, netAnchors...)) {
		return
	}
	if loc := netUsePattern.FindStringIndex(line); loc != nil {
		if m := netProgPattern.FindStringSubmatch(line[loc[0]:loc[1]]); m != nil {
			b.add(CapNetwork, strings.ToLower(m[1]), mention, ev, "")
			return
		}
	}
	if loc := netWordPattern.FindStringIndex(line); loc != nil && !mention {
		if m := netProgPattern.FindStringSubmatch(line[loc[0]:loc[1]]); m != nil {
			b.add(CapNetwork, strings.ToLower(m[1]), mention, ev, "")
		}
	}
}

func insideSpan(pos int, spans [][]int) bool {
	for _, s := range spans {
		if pos >= s[0] && pos < s[1] {
			return true
		}
		if s[0] > pos {
			break
		}
	}
	return false
}

func urlHost(rawURL string) string {
	idx := strings.Index(rawURL, "://")
	if idx < 0 {
		return ""
	}
	rest := rawURL[idx+3:]
	if cut := strings.IndexAny(rest, "/?#\\"); cut >= 0 {
		rest = rest[:cut]
	}
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		rest = rest[at+1:]
	}
	if strings.HasPrefix(rest, "[") {
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return ""
		}
		rest = rest[1:end]
	} else if colon := strings.IndexByte(rest, ':'); colon >= 0 {
		rest = rest[:colon]
	}
	host := strings.ToLower(strings.TrimSuffix(rest, "."))
	if host == "" || len(host) > maxHostLen {
		return ""
	}
	return host
}

func scanSensitivePaths(b *profileBuilder, line string, ev Evidence, mention bool) {
	for i, pat := range sensitivePathPatterns {
		for _, loc := range pat.FindAllStringIndex(line, -1) {
			raw := line[loc[0]:loc[1]]
			cleaned := cleanSensitivePath(raw, i == 1)
			b.add(CapSensitivePaths, truncateUTF8(cleaned, maxTargetLen), mention, ev, "")
		}
	}
}

func cleanSensitivePath(raw string, isEnvPattern bool) string {
	s := strings.Trim(raw, " \t\"'`=(),:;")
	s = strings.TrimRight(s, "/")
	if isEnvPattern {
		s = strings.TrimPrefix(s, "/")
	}
	return s
}

func scanCredentials(b *profileBuilder, line string, ev Evidence, mention bool) [][]int {
	var literalSpans [][]int
	for i, pat := range tokenEnvVarPatterns {
		for _, loc := range pat.FindAllStringIndex(line, -1) {
			target := credentialTarget(i, line[loc[0]:loc[1]])
			b.add(CapCredentials, target, mention, ev, "")
			if i == 4 || i == 5 {
				literalSpans = append(literalSpans, loc)
			}
		}
	}
	if len(literalSpans) > 1 {
		slices.SortFunc(literalSpans, func(a, b []int) int { return a[0] - b[0] })
	}
	return literalSpans
}

// credentialTarget extracts only an env variable name or a fixed literal kind,
// never a secret or variable value.
func credentialTarget(patternIndex int, match string) string {
	switch patternIndex {
	case 0:
		name := strings.TrimPrefix(match, "$")
		name = strings.TrimPrefix(name, "{")
		name = strings.TrimSuffix(name, "}")
		return strings.ToUpper(name)
	case 1:
		if m := envVarTailPattern.FindStringSubmatch(match); m != nil {
			return strings.ToUpper(m[0])
		}
		return ""
	case 2:
		name, _, _ := strings.Cut(match, "=")
		return strings.ToUpper(strings.TrimSpace(name))
	case 3:
		return strings.ToUpper(match)
	case 4:
		switch {
		case strings.HasPrefix(match, "sk-"):
			return "literal:api_key"
		case strings.HasPrefix(match, "ghp_"), strings.HasPrefix(match, "github_pat_"):
			return "literal:github_token"
		case strings.HasPrefix(match, "xoxb-"), strings.HasPrefix(match, "xoxp-"):
			return "literal:slack_token"
		case strings.HasPrefix(match, "AKIA"):
			return "literal:aws_access_key"
		default:
			return "literal:secret"
		}
	case 5:
		return "literal:bearer_token"
	default:
		return ""
	}
}

func scanInstructions(b *profileBuilder, line string, ev Evidence, mention bool) {
	replaced := injectionReplacer.Replace(line)
	if !matchesAny(injectionPatterns, replaced) {
		return
	}
	norm := strings.ToLower(strings.Join(strings.Fields(replaced), " "))
	b.add(CapInstructions, truncateUTF8(norm, maxTargetLen), mention, ev, "")
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
