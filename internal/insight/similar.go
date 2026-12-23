package insight

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	similarThreshold = 0.18
	minSharedWords   = 3
	maxSharedWords   = 3
	maxStripPasses   = 16
)

// Doc is one skill considered for similarity detection.
type Doc struct {
	ID          string
	Name        string
	Description string
}

// Pair is two skills whose weighted cosine similarity meets the threshold.
// A and B are ordered lexicographically by ID, Score is cosine similarity in
// [0, 1], and Shared holds the three highest-weighted common words as they
// appear in the original text.
type Pair struct {
	A      string
	B      string
	Score  float64
	Shared []string
}

// delimitingClause matches exclusion phrases ("Not for", "Do not", "No usar",
// "No es para") that start at the beginning of a description or after a clause
// separator, up to the end of that sentence. Keeping the boundary punctuation
// lets consecutive clauses be stripped on the next pass without merging words.
var delimitingClause = regexp.MustCompile(`(?i)(^|[.;,!?—–(]|\s-\s)\s*(?:not\s+for|do\s+not|no\s+usar|no\s+es\s+para)\b[^;!?]*?(\.\s|\.$|[;!?]|$)`)

// stopwords holds common function words and skill-description boilerplate in
// English and Spanish, already lowercased and without accents.
var stopwords = map[string]struct{}{
	// English
	"a": {}, "about": {}, "after": {}, "again": {}, "agent": {}, "agents": {},
	"all": {}, "also": {}, "always": {}, "an": {}, "and": {}, "any": {},
	"apply": {}, "are": {}, "as": {}, "at": {}, "be": {}, "because": {},
	"been": {}, "before": {}, "being": {}, "between": {}, "both": {}, "but": {},
	"by": {}, "can": {}, "claude": {}, "code": {}, "coding": {}, "could": {},
	"create": {}, "description": {}, "did": {}, "do": {}, "does": {}, "doing": {},
	"down": {}, "during": {}, "each": {}, "eg": {}, "etc": {}, "even": {},
	"every": {}, "few": {}, "file": {}, "files": {}, "for": {}, "from": {},
	"get": {}, "had": {}, "has": {}, "have": {}, "having": {}, "he": {},
	"help": {}, "helps": {}, "her": {}, "here": {}, "hers": {}, "herself": {},
	"him": {}, "himself": {}, "his": {}, "how": {}, "ie": {}, "if": {},
	"in": {}, "into": {}, "is": {}, "it": {}, "its": {}, "itself": {},
	"just": {}, "like": {}, "may": {}, "me": {}, "might": {}, "more": {},
	"most": {}, "must": {}, "my": {}, "myself": {}, "name": {}, "need": {},
	"needs": {}, "new": {}, "no": {}, "nor": {}, "not": {}, "now": {},
	"of": {}, "off": {}, "on": {}, "once": {}, "only": {}, "or": {},
	"other": {}, "our": {}, "ours": {}, "ourselves": {}, "out": {}, "over": {},
	"own": {}, "same": {}, "see": {}, "she": {}, "should": {}, "skill": {},
	"skills": {}, "so": {}, "some": {}, "such": {}, "than": {}, "that": {},
	"the": {}, "their": {}, "theirs": {}, "them": {}, "themselves": {}, "then": {},
	"there": {}, "these": {}, "they": {}, "this": {}, "those": {}, "through": {},
	"to": {}, "too": {}, "tool": {}, "tools": {}, "trigger": {}, "triggers": {},
	"under": {}, "until": {}, "up": {}, "use": {}, "used": {}, "user": {},
	"users": {}, "uses": {}, "using": {}, "very": {}, "via": {}, "want": {},
	"wants": {}, "was": {}, "we": {}, "were": {}, "what": {}, "when": {},
	"where": {}, "which": {}, "while": {}, "who": {}, "whom": {}, "why": {},
	"will": {}, "with": {}, "work": {}, "working": {}, "would": {}, "you": {},
	"your": {}, "yours": {}, "yourself": {},
	// Spanish
	"agente": {}, "agentes": {}, "al": {}, "algo": {}, "algun": {}, "alguna": {},
	"algunas": {}, "alguno": {}, "algunos": {}, "ante": {}, "antes": {}, "aplicar": {},
	"aqui": {}, "archivo": {}, "archivos": {}, "asi": {}, "aun": {}, "aunque": {},
	"ayuda": {}, "ayudar": {}, "bajo": {}, "bien": {}, "cada": {}, "codigo": {},
	"como": {}, "con": {}, "contra": {}, "crear": {}, "cual": {}, "cuales": {},
	"cuando": {}, "de": {}, "del": {}, "descripcion": {}, "desde": {}, "donde": {},
	"durante": {}, "el": {}, "ella": {}, "ellas": {}, "ellos": {}, "en": {},
	"entre": {}, "era": {}, "eran": {}, "es": {}, "esa": {}, "esas": {},
	"ese": {}, "eso": {}, "esos": {}, "esta": {}, "estaban": {}, "estado": {},
	"estamos": {}, "estan": {}, "estar": {}, "estas": {}, "este": {}, "esto": {},
	"estos": {}, "fue": {}, "fueron": {}, "ha": {}, "haber": {}, "habia": {},
	"han": {}, "hasta": {}, "hay": {}, "herramienta": {}, "herramientas": {},
	"la": {}, "las": {}, "le": {}, "les": {}, "lo": {}, "los": {},
	"mas": {}, "mi": {}, "mis": {}, "muy": {}, "ni": {}, "nombre": {},
	"nos": {}, "nosotros": {}, "nuestra": {}, "nuestras": {}, "nuestro": {}, "nuestros": {},
	"nueva": {}, "nuevas": {}, "nuevo": {}, "nuevos": {}, "otra": {}, "otras": {},
	"otro": {}, "otros": {}, "para": {}, "pero": {}, "poco": {}, "por": {},
	"porque": {}, "puede": {}, "pueden": {}, "puedo": {}, "que": {}, "quien": {},
	"quienes": {}, "se": {}, "sea": {}, "sean": {}, "segun": {}, "ser": {},
	"si": {}, "sido": {}, "sin": {}, "sobre": {}, "solo": {}, "somos": {},
	"son": {}, "soy": {}, "su": {}, "sus": {}, "tambien": {}, "tanto": {},
	"te": {}, "tener": {}, "tengo": {}, "ti": {}, "tiene": {}, "tienen": {},
	"toda": {}, "todas": {}, "todo": {}, "todos": {}, "tu": {}, "tus": {},
	"un": {}, "una": {}, "unas": {}, "uno": {}, "unos": {}, "usa": {},
	"usado": {}, "usar": {}, "uso": {}, "usted": {}, "ustedes": {}, "usuario": {},
	"usuarios": {}, "ya": {}, "yo": {},
}

type weightedTerm struct {
	id     int
	weight float64
	raw    string
}

type indexedDoc struct {
	id        string
	nameLower string
	descLower string
	terms     []weightedTerm
	norm      float64
}

type sharedHit struct {
	stem   string
	raw    string
	weight float64
}

// Similar returns pairs of distinct-name skills whose weighted cosine
// similarity reaches similarThreshold and that share at least minSharedWords
// terms. Descriptions that name the other skill are excluded. The result does
// not depend on the order of docs.
func Similar(docs []Doc) []Pair {
	if len(docs) < 2 {
		return nil
	}

	sorted := slices.Clone(docs)
	slices.SortStableFunc(sorted, func(a, b Doc) int {
		if c := cmp.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Description, b.Description)
	})

	vocab := make(map[string]int, len(sorted)*8)
	termsByID := make([]string, 0, len(sorted)*8)
	rawTerms := make([]map[int]weightedTerm, len(sorted))
	df := make([]int, 0, len(sorted)*8)
	indexed := make([]indexedDoc, len(sorted))

	intern := func(stem string) int {
		if id, ok := vocab[stem]; ok {
			return id
		}
		id := len(termsByID)
		vocab[stem] = id
		termsByID = append(termsByID, stem)
		df = append(df, 0)
		return id
	}

	for i, d := range sorted {
		nameLower := strings.ToLower(strings.TrimSpace(d.Name))
		// Keep the full original description for mention checks so a cross-reference
		// inside a "Not for" clause still excludes the pair.
		descLower := strings.ToLower(d.Description)
		cleaned := stripDelimitingClauses(d.Description)

		seen := make(map[int]weightedTerm, 24)
		addField := func(text string, fieldWeight float64) {
			inField := make(map[int]struct{}, 16)
			for _, orig := range docTokens(text) {
				stem, ok := normalizeTerm(orig)
				if !ok {
					continue
				}
				tid := intern(stem)
				if _, dup := inField[tid]; dup {
					continue
				}
				inField[tid] = struct{}{}
				wt, exists := seen[tid]
				if !exists {
					wt = weightedTerm{id: tid, raw: orig}
					df[tid]++
				}
				wt.weight += fieldWeight
				seen[tid] = wt
			}
		}

		addField(d.Name, float64(nameWeight))
		addField(cleaned, float64(textWeight))

		rawTerms[i] = seen
		indexed[i] = indexedDoc{
			id:        d.ID,
			nameLower: nameLower,
			descLower: descLower,
		}
	}

	n := float64(len(indexed))
	idf := make([]float64, len(df))
	for tid, count := range df {
		idf[tid] = math.Log(1 + n/float64(count))
	}

	postings := make([][]int, len(df))
	for i := range indexed {
		m := rawTerms[i]
		if len(m) == 0 {
			continue
		}
		terms := make([]weightedTerm, 0, len(m))
		for _, wt := range m {
			wt.weight *= idf[wt.id]
			terms = append(terms, wt)
		}
		slices.SortFunc(terms, func(a, b weightedTerm) int {
			return cmp.Compare(a.id, b.id)
		})
		var sumSq float64
		for _, wt := range terms {
			sumSq += wt.weight * wt.weight
			postings[wt.id] = append(postings[wt.id], i)
		}
		indexed[i].terms = terms
		indexed[i].norm = math.Sqrt(sumSq)
	}

	accCount := make([]int, len(indexed))
	touched := make([]int, 0, 64)
	var pairs []Pair

	for i := range indexed {
		a := &indexed[i]
		if len(a.terms) < minSharedWords || a.norm == 0 {
			continue
		}
		touched = touched[:0]
		for _, wt := range a.terms {
			plist := postings[wt.id]
			// postings[tid] is strictly ascending, so scan backwards only until j <= i.
			for k := len(plist) - 1; k >= 0; k-- {
				j := plist[k]
				if j <= i {
					break
				}
				if accCount[j] == 0 {
					touched = append(touched, j)
				}
				accCount[j]++
			}
		}

		for _, j := range touched {
			cnt := accCount[j]
			accCount[j] = 0
			if cnt < minSharedWords {
				continue
			}
			b := &indexed[j]
			if b.norm == 0 {
				continue
			}
			score := roundScore(dotProduct(a.terms, b.terms) / (a.norm * b.norm))
			if score < similarThreshold || isExcludedPair(*a, *b) {
				continue
			}
			pairs = append(pairs, Pair{
				A:      a.id,
				B:      b.id,
				Score:  score,
				Shared: topSharedTerms(a.terms, b.terms, termsByID),
			})
		}
	}

	slices.SortFunc(pairs, func(a, b Pair) int {
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(a.A, b.A); c != 0 {
			return c
		}
		return cmp.Compare(a.B, b.B)
	})
	return pairs
}

// roundScore drops the last bits of a score, which change with the order of
// the terms and with the processor, so equal pairs tie everywhere.
func roundScore(score float64) float64 {
	return math.Round(score*1e9) / 1e9
}

func dotProduct(a, b []weightedTerm) float64 {
	var dot float64
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ta, tb := a[ia], b[ib]
		switch {
		case ta.id < tb.id:
			ia++
		case ta.id > tb.id:
			ib++
		default:
			dot += ta.weight * tb.weight
			ia++
			ib++
		}
	}
	return dot
}

// topSharedTerms keeps only the top maxSharedWords hits in a stack array to
// avoid allocating and sorting every shared word for matched pairs.
func topSharedTerms(a, b []weightedTerm, termsByID []string) []string {
	var top [maxSharedWords]sharedHit
	n := 0
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ta, tb := a[ia], b[ib]
		switch {
		case ta.id < tb.id:
			ia++
		case ta.id > tb.id:
			ib++
		default:
			cand := sharedHit{
				stem:   termsByID[ta.id],
				raw:    ta.raw,
				weight: ta.weight * tb.weight,
			}
			insertTopHit(&top, &n, cand)
			ia++
			ib++
		}
	}
	shared := make([]string, n)
	for i := range n {
		shared[i] = top[i].raw
	}
	return shared
}

func insertTopHit(top *[maxSharedWords]sharedHit, n *int, cand sharedHit) {
	pos := *n
	for pos > 0 && sharedHitLess(cand, top[pos-1]) {
		pos--
	}
	if pos >= maxSharedWords {
		return
	}
	limit := *n
	if limit < maxSharedWords {
		limit++
		*n = limit
	}
	for k := limit - 1; k > pos; k-- {
		top[k] = top[k-1]
	}
	top[pos] = cand
}

func sharedHitLess(a, b sharedHit) bool {
	if a.weight != b.weight {
		return a.weight > b.weight
	}
	return a.stem < b.stem
}

func isExcludedPair(a, b indexedDoc) bool {
	if a.nameLower != "" && a.nameLower == b.nameLower {
		return true
	}
	return containsSkillName(a.descLower, b.nameLower) || containsSkillName(b.descLower, a.nameLower)
}

func containsSkillName(descLower, nameLower string) bool {
	if nameLower == "" || descLower == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(descLower[offset:], nameLower)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(nameLower)
		leftOK := start == 0 || !isNameRune(lastRune(descLower[:start]))
		rightOK := end == len(descLower) || !isNameRune(firstRune(descLower[end:]))
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func isNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_'
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

// stripDelimitingClauses collapses lines first so folded YAML descriptions
// like "Not for A,\nB, or C." are removed as a single clause.
func stripDelimitingClauses(desc string) string {
	cur := oneLine(desc)
	for range maxStripPasses {
		next := delimitingClause.ReplaceAllString(cur, "$1 $2")
		if next == cur {
			break
		}
		cur = next
	}
	return cur
}

// docTokens reuses words from insight.go. Only NFD inputs with combining marks
// are stripped beforehand so words does not split accented words in two.
func docTokens(s string) []string {
	if strings.ContainsFunc(s, isCombiningMark) {
		s = stripCombining(s)
	}
	return words(s)
}

func isCombiningMark(r rune) bool { return unicode.Is(unicode.Mn, r) }

func stripCombining(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isCombiningMark(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeTerm(orig string) (string, bool) {
	norm := stripAccents(orig)
	if utf8.RuneCountInString(norm) < 2 || !strings.ContainsFunc(norm, unicode.IsLetter) {
		return "", false
	}
	if _, stop := stopwords[norm]; stop {
		return "", false
	}
	stem := simpleStem(norm)
	if _, stop := stopwords[stem]; stop {
		return "", false
	}
	return stem, true
}

func stripAccents(s string) string {
	ascii := true
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isCombiningMark(r) {
			continue
		}
		b.WriteRune(foldLatin(r))
	}
	return b.String()
}

func foldLatin(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ä', 'ã', 'å', 'ā', 'ă', 'ą':
		return 'a'
	case 'é', 'è', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě':
		return 'e'
	case 'í', 'ì', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į':
		return 'i'
	case 'ó', 'ò', 'ô', 'ö', 'õ', 'ō', 'ŏ', 'ő':
		return 'o'
	case 'ú', 'ù', 'û', 'ü', 'ũ', 'ū', 'ŭ', 'ů':
		return 'u'
	case 'ñ', 'ń', 'ň':
		return 'n'
	case 'ç', 'ć', 'č':
		return 'c'
	case 'ý', 'ÿ':
		return 'y'
	case 'ž', 'ź', 'ż':
		return 'z'
	case 'š', 'ś', 'ş':
		return 's'
	case 'ł':
		return 'l'
	case 'đ':
		return 'd'
	case 'ř':
		return 'r'
	case 'ť':
		return 't'
	case 'ď':
		return 'd'
	case 'ğ':
		return 'g'
	default:
		return r
	}
}

func simpleStem(w string) string {
	if len(w) <= 3 {
		return w
	}
	if len(w) > 4 && strings.HasSuffix(w, "ies") {
		return w[:len(w)-3] + "y"
	}
	if len(w) > 6 && (strings.HasSuffix(w, "ciones") || strings.HasSuffix(w, "siones")) {
		return w[:len(w)-2]
	}
	if len(w) > 4 && (strings.HasSuffix(w, "sses") || strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "shes")) {
		return w[:len(w)-2]
	}
	if strings.HasSuffix(w, "s") &&
		!strings.HasSuffix(w, "ss") &&
		!strings.HasSuffix(w, "us") &&
		!strings.HasSuffix(w, "is") {
		return w[:len(w)-1]
	}
	return w
}
