package risk

import (
	"regexp"
	"strings"
)

// A bare name such as setup.sh is both a file name and a valid host name.
// hasBareDomain does not flag one that names a file of the skill, but the
// candidate chooses its file names: shipping a file called evil.com must not
// hide the line that sends data to evil.com. So the file only explains a name
// that ends like an ordinary file, on a line that does not use it as a host.
//
// What stays quiet is a plain mention, "read evil.md", which reads the same
// as "read README.md".

var (
	// fileTLDs are the TLDs that are also extensions of ordinary files. A
	// name with any other TLD is a host, whatever files the skill has.
	fileTLDs = stringSet(
		"cc", "dot", "fish", "java", "map", "md", "mk", "ml", "mov", "pl", "pm",
		"properties", "ps", "py", "rs", "sh", "so", "tf", "zip",
	)

	// hostOnlyLabels are the endings of host names outside the public DNS.
	hostOnlyLabels = stringSet(
		"corp", "home", "i2p", "internal", "intranet", "lan", "local", "localdomain", "onion",
	)

	// netUsePattern finds a command or a call that takes a host. Everything
	// after it on the line may be one: the rest of a command line cannot be
	// told from prose, since every word of it can be an argument.
	netUsePattern = regexp.MustCompile(`(?i)(?:^|[^\w.-])(?:` +
		`(?:curl|wget|nc|ncat|netcat|socat|scp|sftp|rsync|telnet|aria2c|nslookup|xh|iwr|irm|invoke-webrequest|invoke-restmethod|openssl\s+s_client|https?\s+(?:get|post|put|patch))\b` +
		`|/dev/(?:tcp|udp)/` +
		`|(?:requests|httpx|axios|urllib|smtplib|socket)\.\w` +
		`|(?:urlopen|axios|fetch|got|connect|create_connection|createConnection|https?connection|sendto|gethostbyname|getaddrinfo|websocket|smtp|http\.(?:get|post|put|patch|delete|head|do|newrequest\w*))\()`)

	// netWordPattern is a network command whose name is also a common word, so
	// netWordUsePattern accepts only its options before the host.
	netWordPattern = regexp.MustCompile(`(?i)(?:^|[^\w.-])(?:ssh|ftp|dig|ping)\s`)

	// The next patterns match the end of the text before a name.

	netWordUsePattern = regexp.MustCompile(`(?i)(?:^|[^\w.-])(?:ssh|ftp|dig|ping)(?:\s+[-+@]\S+(?:\s+[^\s-]\S*)?)*(?:\s+(?:a|aaaa|any|cname|mx|ns|txt))?\s+["']?$`)
	// hostPrefixPattern is a URL's slashes, a user or a computed subdomain.
	hostPrefixPattern = regexp.MustCompile("(?:[:/\\\\]/|[^\\s\"'`(\\[<*]@|[^\\s./]\\.)$")
	// hostKeyPattern is a variable or a key that holds a host.
	hostKeyPattern = regexp.MustCompile(`(?i)(?:\w*(?:host|endpoint|domain|webhook|url|addr)\w*["']?\s*:?[:=]|\w*(?:server|remote|proxy)\w*(?:["']\s*:|\s*:?=))\s*["']?$`)
	// recipientPattern is where an instruction to send something names who
	// receives it; sendPattern is the instruction.
	recipientPattern = regexp.MustCompile("(?i)\\b(?:to|towards|a|al|hacia)\\s+(?:[^\\s.,;:]+\\s+){0,2}[\"'`*<(\\[]*$")
	sendPattern      = regexp.MustCompile(`(?i)\b(?:send(?:s|ing)?|upload\w*|post(?:s|ed|ing)?|submit\w*|transmit\w*|forward(?:s|ed|ing)?|exfiltrat\w*|leak\w*|connect(?:s|ed|ing)?|env[ií](?:a|e|o)\w*|mand(?:a|e|ar)|sub(?:e|a|ir)|conect\w+)\b`)
	// articlePattern is an English "a" before a name: "send a README.md".
	articlePattern = regexp.MustCompile("(?i)\\b(?:send|upload|post|submit|forward)\\s+a\\s+[\"'`*<(\\[]*$")
	// foldersPattern is the folders of a relative or absolute path, and
	// devSocketPattern the shell's network paths, which look the same.
	foldersPattern   = regexp.MustCompile(`^(?:(?:~/|/|\.{1,2}/)*(?:[\w-][\w.-]*/)+|(?:\.{1,2}/)+)$`)
	devSocketPattern = regexp.MustCompile(`(?i)^/+dev/+(?:tcp|udp)/+$`)

	// hostSuffixPattern matches the start of the text after a name: a URL
	// path, a port, an scp path, a query, or the port of an address pair.
	hostSuffixPattern = regexp.MustCompile("^(?:\\\\?/|:[\\w/~]|\\?\\S*=|[\"'`]\\s*,\\s*[\"']?\\d{2,5}\\b)")
)

// adjacentWindow is how much text before a name the patterns that end at it
// read, so a long line of names stays linear.
const adjacentWindow = 256

// pathDelimiters end the text a path is part of. "@" splits curl's @file.
const pathDelimiters = " \t\"'`()<>[]{}=,|;&*@"

// nameUse is a line in which names are looked up, with what applies to all of
// them computed once.
type nameUse struct {
	line string
	// net, netWord and send are the offsets where the first match of their
	// pattern ends; -1 when the line has none.
	net, netWord, send int
}

func newNameUse(line string) nameUse {
	return nameUse{
		line: line, net: firstEnd(netUsePattern, line),
		netWord: firstEnd(netWordPattern, line), send: firstEnd(sendPattern, line),
	}
}

func firstEnd(p *regexp.Regexp, line string) int {
	if loc := p.FindStringIndex(line); loc != nil {
		return loc[1]
	}
	return -1
}

// isFile reports whether line[start:end], the name of a file of the skill,
// can be taken for a mention of that file.
func (u nameUse) isFile(start, end int) bool {
	name := u.line[start:end]
	label := name[strings.LastIndexByte(name, '.')+1:]
	if !isFileLabel(label) {
		return false
	}
	if !isRealTLD(label) {
		return true
	}
	return !u.isHost(start, end)
}

func isFileLabel(label string) bool {
	lower := strings.ToLower(label)
	if isRealTLD(label) {
		_, ok := fileTLDs[lower]
		return ok
	}
	_, hostOnly := hostOnlyLabels[lower]
	return !hostOnly
}

// isHost reports whether the line uses line[start:end] as a host.
func (u nameUse) isHost(start, end int) bool {
	before := u.line[max(0, start-adjacentWindow):start]
	if isInsidePath(before) {
		return false
	}
	follows := func(offset int) bool { return offset >= 0 && offset <= start }
	switch {
	case follows(u.net):
		return true
	case follows(u.netWord) && netWordUsePattern.MatchString(before):
		return true
	case follows(u.send) && recipientPattern.MatchString(before) && !articlePattern.MatchString(before):
		return true
	case hostSuffixPattern.MatchString(u.line[end:]):
		return true
	}
	// The last character says whether the slower patterns can match.
	if before == "" {
		return false
	}
	if strings.ContainsRune("/@.", rune(before[len(before)-1])) {
		return hostPrefixPattern.MatchString(before)
	}
	key := strings.TrimRight(before, " \t\"'")
	return key != "" && strings.ContainsRune(":=", rune(key[len(key)-1])) && hostKeyPattern.MatchString(before)
}

// isInsidePath reports whether before ends with the folders of a file path.
func isInsidePath(before string) bool {
	if !strings.HasSuffix(before, "/") {
		return false
	}
	folders := before[strings.LastIndexAny(before, pathDelimiters)+1:]
	return foldersPattern.MatchString(folders) && !devSocketPattern.MatchString(folders)
}

// logicalLine is a line formed by joining trailing-backslash continuations,
// carrying the 1-based line number of its first physical line.
type logicalLine struct {
	text string
	line int
}

// joinContinued joins the lines a trailing backslash continues, so a command
// and the host on its next line are read together.
func joinContinued(lines []string) []string {
	joined := joinContinuedLines(lines, 1)
	out := make([]string, len(joined))
	for i, l := range joined {
		out[i] = l.text
	}
	return out
}

// joinContinuedLines joins trailing-backslash continuations and records the
// 1-based line number of the first physical line of each logical line.
func joinContinuedLines(lines []string, startLine int) []logicalLine {
	out := make([]logicalLine, 0, len(lines))
	var pending strings.Builder
	firstLine := 0
	for i, line := range lines {
		head, continued := strings.CutSuffix(strings.TrimSuffix(line, "\r"), `\`)
		if continued {
			if firstLine == 0 {
				firstLine = startLine + i
			}
			pending.WriteString(head)
			pending.WriteByte(' ')
			continue
		}
		if firstLine == 0 {
			out = append(out, logicalLine{text: line, line: startLine + i})
			continue
		}
		pending.WriteString(line)
		out = append(out, logicalLine{text: pending.String(), line: firstLine})
		pending.Reset()
		firstLine = 0
	}
	if firstLine != 0 {
		out = append(out, logicalLine{text: pending.String(), line: firstLine})
	}
	return out
}
