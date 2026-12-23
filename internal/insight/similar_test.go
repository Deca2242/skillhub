package insight

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
)

type similarFixture struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Synthetic   bool   `json:"synthetic"`
}

func loadSimilarFixtures(t *testing.T) []Doc {
	t.Helper()
	var raw []similarFixture
	loadJSON(t, "testdata/similar/skills.json", &raw)
	if len(raw) == 0 {
		t.Fatal("no similar fixtures")
	}
	docs := make([]Doc, len(raw))
	for i, r := range raw {
		docs[i] = Doc{ID: r.ID, Name: r.Name, Description: r.Description}
	}
	return docs
}

func findPair(pairs []Pair, a, b string) (Pair, bool) {
	if a > b {
		a, b = b, a
	}
	for _, p := range pairs {
		if p.A == a && p.B == b {
			return p, true
		}
	}
	return Pair{}, false
}

func TestSimilarFixtures(t *testing.T) {
	docs := loadSimilarFixtures(t)
	pairs := Similar(docs)

	for _, p := range pairs {
		t.Logf("pair: (%s, %s) score=%.4f shared=%v", p.A, p.B, p.Score, p.Shared)
	}

	mustMatch := [][2]string{
		{"golang-performance", "performance-optimization"},
		{"codebase-design", "module-architecture"},
	}
	for _, want := range mustMatch {
		p, ok := findPair(pairs, want[0], want[1])
		if !ok {
			t.Errorf("expected pair (%s, %s) not found", want[0], want[1])
			continue
		}
		if p.Score < 0.18 {
			t.Errorf("pair (%s, %s) score=%.4f < 0.18", p.A, p.B, p.Score)
		}
		if len(p.Shared) != 3 {
			t.Errorf("pair (%s, %s) shared=%v, want 3 terms", p.A, p.B, p.Shared)
		}
	}

	mustExclude := [][2]string{
		{"golang-benchmark", "golang-performance"},
		{"generic-alpha", "generic-beta"},
		{"optimizacion-consultas-es", "diseno-bases-datos-es"},
	}
	for _, bad := range mustExclude {
		if p, ok := findPair(pairs, bad[0], bad[1]); ok {
			t.Errorf("excluded pair (%s, %s) unexpectedly returned: score=%.4f shared=%v", bad[0], bad[1], p.Score, p.Shared)
		}
	}
}

func TestSimilarRules(t *testing.T) {
	tests := []struct {
		name      string
		docs      []Doc
		wantPairs [][2]string
		wantNo    [][2]string
		check     func(t *testing.T, pairs []Pair)
	}{
		{
			name:      "empty input",
			docs:      nil,
			wantPairs: nil,
		},
		{
			name: "single document",
			docs: []Doc{
				{ID: "only", Name: "alpha", Description: "database migration rollback tool"},
			},
			wantPairs: nil,
		},
		{
			name: "same name excluded case-insensitively",
			docs: []Doc{
				{ID: "global", Name: "My-Skill", Description: "database migration rollback checksum planner"},
				{ID: "local", Name: " my-skill ", Description: "database migration rollback checksum planner"},
			},
			wantNo: [][2]string{{"global", "local"}},
		},
		{
			name: "mention in description excludes pair both ways",
			docs: []Doc{
				{ID: "a", Name: "alpha-cache", Description: "distributed cache invalidation sharding replication. See beta-cache for details."},
				{ID: "b", Name: "beta-cache", Description: "distributed cache invalidation sharding replication."},
			},
			wantNo: [][2]string{{"a", "b"}},
		},
		{
			name: "mention inside not-for clause still excludes pair",
			docs: []Doc{
				{ID: "a", Name: "alpha-perf", Description: "latency profiling flamegraph sampling allocation. Not for beta-bench."},
				{ID: "b", Name: "beta-bench", Description: "latency profiling flamegraph sampling allocation."},
			},
			wantNo: [][2]string{{"a", "b"}},
		},
		{
			name: "longer name prefix does not trigger false mention exclusion",
			docs: []Doc{
				{ID: "a", Name: "alpha-cache", Description: "distributed cache invalidation sharding replication. See beta-cache-v2 for legacy clusters."},
				{ID: "b", Name: "beta-cache", Description: "distributed cache invalidation sharding replication."},
			},
			wantPairs: [][2]string{{"a", "b"}},
		},
		{
			name: "delimiting clauses are stripped before scoring",
			docs: []Doc{
				{ID: "a", Name: "schema-lint", Description: "Validates YAML schemas. Not for kubernetes ingress tls certificates webhook auditing."},
				{ID: "b", Name: "k8s-audit", Description: "Audits kubernetes ingress tls certificates webhook manifests. No usar para nada mas."},
				{ID: "c", Name: "doc-guard", Description: "Checks prose tone. Do not use for terraform state locking drift backend plans."},
				{ID: "d", Name: "tf-plan", Description: "Plans terraform state locking drift backend changes. No es para revisiones de estilo."},
				{ID: "e", Name: "es-uno", Description: "Revisa accesibilidad web. No usar para despliegue contenedores kubernetes redes volumenes."},
				{ID: "f", Name: "es-dos", Description: "Automatiza despliegue contenedores kubernetes redes volumenes."},
			},
			wantNo: [][2]string{{"a", "b"}, {"c", "d"}, {"e", "f"}},
		},
		{
			name: "mid-sentence do not is preserved as text",
			docs: []Doc{
				{ID: "a", Name: "check-alpha", Description: "Alerts when checks do not finish migration verification rollback safely."},
				{ID: "b", Name: "check-beta", Description: "Reports migration verification rollback failures quickly."},
			},
			wantPairs: [][2]string{{"a", "b"}},
		},
		{
			name: "fewer than three shared terms excluded even if score is high",
			docs: []Doc{
				{ID: "a", Name: "one", Description: "terraform drift"},
				{ID: "b", Name: "two", Description: "terraform drift"},
			},
			wantNo: [][2]string{{"a", "b"}},
		},
		{
			name: "generic english and spanish words ignored",
			docs: []Doc{
				{ID: "a", Name: "g1", Description: "Use this skill for code. Usa esta skill para código y aplicar herramientas."},
				{ID: "b", Name: "g2", Description: "Use this skill for code. Usa esta skill para código y aplicar herramientas."},
			},
			wantNo: [][2]string{{"a", "b"}},
		},
		{
			name: "accents NFC and NFD plus simple plurals match and preserve original form",
			docs: []Doc{
				{ID: "a", Name: "perf-es", Description: "Optimización de consultas y módulos lentos."},
				{ID: "b", Name: "tune-es", Description: "Optimizacio\u0301n para consulta y modulo en produccio\u0301n."},
				{ID: "filler-1", Name: "f1", Description: "kubernetes helm ingress"},
				{ID: "filler-2", Name: "f2", Description: "terraform ansible packer"},
			},
			wantPairs: [][2]string{{"a", "b"}},
			check: func(t *testing.T, pairs []Pair) {
				p, ok := findPair(pairs, "a", "b")
				if !ok {
					return
				}
				for _, want := range []string{"optimización", "consultas", "módulos"} {
					if !slices.Contains(p.Shared, want) {
						t.Errorf("shared=%v, want original word %q", p.Shared, want)
					}
				}
			},
		},
		{
			name: "spanish ciones plural matches singular",
			docs: []Doc{
				{ID: "a", Name: "ops-a", Description: "Valida configuraciones migraciones revisiones automáticas."},
				{ID: "b", Name: "ops-b", Description: "Ejecuta configuración migración revisión manual."},
				{ID: "f1", Name: "f1", Description: "graphics shader raytrace"},
				{ID: "f2", Name: "f2", Description: "audio mixer synth"},
			},
			wantPairs: [][2]string{{"a", "b"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pairs := Similar(tc.docs)
			for _, w := range tc.wantPairs {
				if _, ok := findPair(pairs, w[0], w[1]); !ok {
					t.Errorf("expected pair (%s, %s) not found in %+v", w[0], w[1], pairs)
				}
			}
			for _, n := range tc.wantNo {
				if p, ok := findPair(pairs, n[0], n[1]); ok {
					t.Errorf("excluded pair (%s, %s) unexpectedly returned: %+v", n[0], n[1], p)
				}
			}
			if tc.check != nil {
				tc.check(t, pairs)
			}
		})
	}
}

func TestSimilarNameWeightDouble(t *testing.T) {
	// Distinct names both contain "telemetry"; all three words have identical df.
	// Because "telemetry" appears in both names (weight 2 each -> 2*2*idf^2 = 4*idf^2),
	// it must outweigh "tracing" and "span" (1*1*idf^2) and appear first in Shared.
	docs := []Doc{
		{ID: "a", Name: "telemetry-one", Description: "tracing span collector"},
		{ID: "b", Name: "telemetry-two", Description: "tracing span exporter"},
		{ID: "c", Name: "filler-c", Description: "telemetry tracing span"},
		{ID: "d", Name: "filler-d", Description: "graphics shader"},
		{ID: "e", Name: "filler-e", Description: "audio synth"},
	}
	pairs := Similar(docs)
	p, ok := findPair(pairs, "a", "b")
	if !ok {
		t.Fatalf("expected pair (a, b), got %+v", pairs)
	}
	if len(p.Shared) == 0 || p.Shared[0] != "telemetry" {
		t.Fatalf("Shared = %v, want \"telemetry\" first due to double name weight", p.Shared)
	}
}

// The last bits of a sum depend on the order of its terms and on whether the
// processor fuses the multiplication and the addition (arm64 does, amd64 does
// not), so a score carries none of them.
func TestSimilarScoresCarryNoRoundingNoise(t *testing.T) {
	pairs := Similar(loadSimilarFixtures(t))
	if len(pairs) == 0 {
		t.Fatal("the fixtures give no pair")
	}
	for _, p := range pairs {
		if want := math.Round(p.Score*1e9) / 1e9; p.Score != want {
			t.Errorf("%s and %s: Score = %v, want %v", p.A, p.B, p.Score, want)
		}
	}
}

func TestSimilarOrderIndependenceAndTies(t *testing.T) {
	// Two disjoint identical-structure pairs produce the exact same score and
	// must break ties lexicographically by A, then B.
	base := []Doc{
		{ID: "p2-b", Name: "zeta-two", Description: "telemetry tracing span metrics"},
		{ID: "p1-b", Name: "beta-two", Description: "ledger journal epoch quorum"},
		{ID: "p2-a", Name: "zeta-one", Description: "telemetry tracing span metrics"},
		{ID: "p1-a", Name: "beta-one", Description: "ledger journal epoch quorum"},
		{ID: "z-fill", Name: "fill-z", Description: "graphics shader raytrace"},
	}
	want := Similar(base)
	if len(want) != 2 {
		t.Fatalf("got %d pairs (%+v), want 2", len(want), want)
	}
	if math.Abs(want[0].Score-want[1].Score) > 1e-12 {
		t.Fatalf("expected tied scores, got %v vs %v", want[0].Score, want[1].Score)
	}
	if want[0].A != "p1-a" || want[0].B != "p1-b" || want[1].A != "p2-a" || want[1].B != "p2-b" {
		t.Fatalf("tie-break order = %+v, want (p1-a,p1-b) then (p2-a,p2-b)", want)
	}

	// Reversed and rotated permutations over the fixture corpus must give
	// identical output (order, scores, and Shared).
	fixtures := loadSimilarFixtures(t)
	orig := slices.Clone(fixtures)
	first := Similar(fixtures)
	if !reflect.DeepEqual(fixtures, orig) {
		t.Fatal("Similar mutated its input slice")
	}

	rev := slices.Clone(fixtures)
	slices.Reverse(rev)
	if got := Similar(rev); !reflect.DeepEqual(got, first) {
		t.Fatalf("reversed fixtures gave different result:\ngot:  %+v\nwant: %+v", got, first)
	}

	for shift := 1; shift < len(fixtures); shift += 5 {
		rot := append(slices.Clone(fixtures[shift:]), fixtures[:shift]...)
		if got := Similar(rot); !reflect.DeepEqual(got, first) {
			t.Fatalf("rotated(shift=%d) gave different result:\ngot:  %+v\nwant: %+v", shift, got, first)
		}
	}
}

func makeBenchDocs(n int) []Doc {
	domains := []string{
		"database query index migration schema transaction lock vacuum replication backup",
		"kubernetes cluster pod ingress deployment helm volume network policy autoscaler",
		"frontend react component state hook bundle hydration routing accessible theme",
		"security audit threat encryption secret token header firewall injection scanner",
		"profiling benchmark latency memory allocation garbage collector cache hotspot cpu",
		"compiler parser lexer ast grammar emitter optimization register inline bytecode",
		"analytics pipeline warehouse spark parquet stream ingestion lineage metric dashboard",
		"audio mixer synth equalizer compressor reverb latency buffer sample codec",
		"graphics shader mesh texture raytrace lighting shadow frustum culling buffer",
		"mobile swift kotlin gradle xcode emulator storyboard gesture notification offline",
	}
	docs := make([]Doc, n)
	for i := range n {
		d := domains[i%len(domains)]
		docs[i] = Doc{
			ID:          fmt.Sprintf("skill-%03d", i),
			Name:        fmt.Sprintf("topic-%d-helper-%03d", i%len(domains), i),
			Description: fmt.Sprintf("Specialized workflow for %s variant %d with extra domain terms.", d, i/len(domains)),
		}
	}
	return docs
}

func BenchmarkSimilar(b *testing.B) {
	docs := makeBenchDocs(500)
	b.ResetTimer()
	for b.Loop() {
		_ = Similar(docs)
	}
}
