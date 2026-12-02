package text

func init() {
	bindMap("themeLabels", themeLabels, map[string]string{
		"design":       "Design & UI",
		"architecture": "Architecture",
		"code-quality": "Code quality",
		"testing":      "Testing",
		"security":     "Security",
		"docs-writing": "Docs & writing",
		"git-workflow": "Git & workflow",
		"devops":       "DevOps & deployment",
		"data-ai":      "Data & AI",
		"media":        "Media",
		"agent-tools":  "Agent tools",
		"research":     "Research",
		"other":        "Other",
	})
}
