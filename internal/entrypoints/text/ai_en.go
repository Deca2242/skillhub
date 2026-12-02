package text

func init() {
	bindDerived("SkillsSummarizeUse", &SkillsSummarizeUse, func() string { return "summarize (<skill> | --all) [--yes]" })
	bind("SkillsSummarizeShort", &SkillsSummarizeShort, "Summarize with AI what a skill is for, or all of them (optional)")
	bind("SkillsSummarizeLong", &SkillsSummarizeLong, "Asks an OpenAI-compatible API you configure for a one-line sentence that says what a skill is for, in the language of the app. It is optional and off by default: without AI, the automatic line keeps working.\n\nTo use it, set the address and the model and, if the service asks for one, the name of the environment variable that holds the key (never the key):\n  skillhub settings set ai_base_url https://api.example.com/v1\n  skillhub settings set ai_model <model>\n  skillhub settings set ai_key_env <VARIABLE>\n\nOnly the name, the description, the titles and the first paragraph of the skill are sent (up to 4 KiB), with no tools. The address must be https, or http only to 127.0.0.1 or [::1] for a local model. The first time, it shows what is sent and where, and asks you to accept it. With --all it says first how many skills there are and asks for confirmation; --yes accepts the notice and the confirmation without asking.\n\nA valid summary is saved in skillhub's own state (insights.json) and is not asked again for the same content and language, even if you change the model. There are no automatic retries. If the answer is not valid, nothing is saved and the automatic line stays. It does not change the themes or your corrections, nor touch the folder of the skill or a lock.")

	bind("FlagSummarizeAll", &FlagSummarizeAll, "summarize every skill that has no AI summary yet")
	bind("FlagSummarizeYes", &FlagSummarizeYes, "accept the AI notice and the confirmation without asking")

	bind("AISkillOrAll", &AISkillOrAll, "Give a skill or use --all.")
	bind("AISkillAndAll", &AISkillAndAll, "Use a skill or --all, not both at the same time.")
	bind("AIDisabledSkill", &AIDisabledSkill, "That skill is disabled: enable it to summarize it.")
	bind("AINeedsYes", &AINeedsYes, "Without a terminal, confirm with --yes; nothing was sent.")
	bind("AINotConfirmed", &AINotConfirmed, "Not confirmed; nothing was sent.")
	bind("AIAllDone", &AIAllDone, "Every skill already has an AI summary for its content and language; nothing was asked.\n")
	bind("AINoticeQuestion", &AINoticeQuestion, "Accept and send?")
	bind("AIBatchQuestion", &AIBatchQuestion, "Continue?")
	bind("TUIAIConfirmKeys", &TUIAIConfirmKeys, "[y] Yes  [n] No")
	bind("TUIAICanceled", &TUIAICanceled, "Canceled: nothing was sent.")
	bind("TUIKeyAISummary", &TUIKeyAISummary, "s summarize with AI")
	bind("TUIKeyAISummaryAll", &TUIKeyAISummaryAll, "n summarize all with AI")
	bind("TUIHelpAI", &TUIHelpAI, "1 Skills, AI summary (optional): s the selected skill • n every one with no summary for its content and language")

	bind("CLICompleteAIBaseURL", &CLICompleteAIBaseURL, "address of an OpenAI-compatible API (https, or http to 127.0.0.1 or [::1])")
	bind("CLICompleteAIModel", &CLICompleteAIModel, "id of the model for the AI summary")
	bind("CLICompleteAIKeyEnv", &CLICompleteAIKeyEnv, "name of the environment variable that holds the key (never the key)")
}
