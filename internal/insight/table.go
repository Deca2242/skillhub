package insight

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed keywords.json
var keywordsJSON []byte

// entry is one theme or technology with the keywords that point to it.
type entry struct {
	ID       string   `json:"id"`
	Keywords []string `json:"keywords"`
}

// table is the versioned keyword data. It is the only thing to maintain:
// the algorithm never changes when a keyword is added (R1).
type table struct {
	Version      int     `json:"version"`
	Themes       []entry `json:"themes"`
	Technologies []entry `json:"technologies"`
}

var (
	tableOnce sync.Once
	tableData table
)

// loadTable decodes the embedded table once. The data is part of the binary,
// so a decoding failure is a programming error, not a runtime condition.
func loadTable() table {
	tableOnce.Do(func() {
		if err := json.Unmarshal(keywordsJSON, &tableData); err != nil {
			panic(fmt.Sprintf("insight: invalid embedded keywords.json: %v", err))
		}
	})
	return tableData
}

// TableVersion reports the version of the embedded keyword table.
func TableVersion() int { return loadTable().Version }
