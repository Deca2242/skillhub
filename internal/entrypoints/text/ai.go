package text

import (
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

// The optional AI summary (docs/design-v3.md section 8), in neutral Spanish
// (S11): skills summarize in the command line, s and n on the Skills tab.

// Help of skills summarize and of the AI settings.
var (
	SkillsSummarizeUse   = "summarize (<skill> | --all) [--yes]"
	SkillsSummarizeShort = "Resume con IA para qué sirve una skill, o todas (opcional)"
	SkillsSummarizeLong  = "Pide a una API compatible con OpenAI que configures una frase de una línea que diga para qué sirve una skill, en el idioma de la app. Es opcional y está apagado por defecto: sin IA, la línea automática sigue funcionando.\n\nPara usarlo, configura la dirección y el modelo, y si el servicio la pide, el nombre de la variable de entorno que tiene la clave (nunca la clave):\n  skillhub settings set ai_base_url https://api.example.com/v1\n  skillhub settings set ai_model <modelo>\n  skillhub settings set ai_key_env <VARIABLE>\n\nSolo se envía el nombre, la descripción, los títulos y el primer párrafo de la skill (hasta 4 KiB), sin herramientas. La dirección debe ser https, o http solo a 127.0.0.1 o [::1] para un modelo local. La primera vez se muestra qué se envía y a qué dirección, y se pide que lo aceptes. Con --all se dice antes cuántas skills son y se pide confirmación; --yes acepta el aviso y la confirmación sin preguntar.\n\nUn resumen válido se guarda en el estado propio de skillhub (insights.json) y no se vuelve a pedir para el mismo contenido e idioma, aunque cambies de modelo. No hay reintentos automáticos. Si la respuesta no es válida, no se guarda nada y queda la línea automática. No cambia los temas ni tus correcciones, ni toca la carpeta de la skill o un lock."

	FlagSummarizeAll = "resume todas las skills que todavía no tienen un resumen con IA"
	FlagSummarizeYes = "acepta el aviso de la IA y la confirmación sin preguntar"

	AISkillOrAll       = "Indica una skill o usa --all."
	AISkillAndAll      = "Usa una skill o --all, no los dos a la vez."
	AIDisabledSkill    = "Esa skill está desactivada: actívala para resumirla."
	AINeedsYes         = "Sin una terminal, confirma con --yes; no se envió nada."
	AINotConfirmed     = "No se confirmó; no se envió nada."
	AIAllDone          = "Todas las skills ya tienen un resumen con IA para su contenido y su idioma; no se pidió nada.\n"
	AINoticeQuestion   = "¿Aceptas y envías?"
	AIBatchQuestion    = "¿Continuar?"
	TUIAIConfirmKeys   = "[s] Sí  [n] No"
	TUIAICanceled      = "Cancelado: no se envió nada."
	TUIKeyAISummary    = "s resumir con IA"
	TUIKeyAISummaryAll = "n resumir todas con IA"
	TUIHelpAI          = "1 Skills, resumen con IA (opcional): s la skill elegida • n todas las que no tienen resumen para su contenido e idioma"

	CLICompleteAIBaseURL = "dirección de una API compatible con OpenAI (https, o http a 127.0.0.1 o [::1])"
	CLICompleteAIModel   = "id del modelo para el resumen con IA"
	CLICompleteAIKeyEnv  = "nombre de la variable de entorno con la clave (nunca la clave)"
)

// AIRedoLine says, before asking, that the skill already has an AI summary
// written for other content or in another language: asking again is another
// request.
func AIRedoLine(name string) string {
	return fmt.Sprintf(tr("%s ya tiene un resumen con IA para otro contenido o idioma: se pedirá de nuevo (otra petición).",
		"%s already has an AI summary for other content or another language: it will be asked again (another request)."), SafeLine(name))
}

// SummaryShown is the «para qué sirve» line as it is shown: escaped, and with
// the note «puede estar desactualizado» when it was written for content the
// skill no longer has, as a corrected theme is marked.
func SummaryShown(summary string, stale bool) string {
	if stale {
		return SafeLine(summary) + " (" + TUIStaleNote + ")"
	}
	return SafeLine(summary)
}

// SettingsAI are the AI keys of settings show: the address without any
// credentials, the model and the name of the key variable, never a key.
func SettingsAI(baseURL, model, keyEnv string) string {
	none := tr("(sin configurar)", "(not set)")
	or := func(v string) string {
		if v == "" {
			return none
		}
		return SafeLine(v)
	}
	return fmt.Sprintf(tr("Resumen con IA, dirección (ai_base_url): %s\nResumen con IA, modelo (ai_model): %s\nVariable de la clave (ai_key_env): %s\n",
		"AI summary, address (ai_base_url): %s\nAI summary, model (ai_model): %s\nKey variable (ai_key_env): %s\n"),
		or(WithoutCredentials(baseURL)), or(model), or(keyEnv))
}

// WithoutCredentials is an address with any user and password removed, so a
// message never repeats them.
func WithoutCredentials(u string) string {
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		return u
	}
	host, path, hasPath := strings.Cut(rest, "/")
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	if hasPath {
		return scheme + "://" + host + "/" + path
	}
	return scheme + "://" + host
}

// AIInvalidSetting refuses an AI setting. For ai_key_env the value is never
// repeated because a key may have been pasted there by mistake; other values
// are escaped and an address loses its credentials. reason says why, when it
// is known.
func AIInvalidSetting(key, value, reason string) string {
	var msg string
	if key == app.KeyAIKeyEnv {
		msg = fmt.Sprintf(tr("valor no válido para %s", "invalid value for %s"), key)
	} else {
		msg = fmt.Sprintf(tr("valor no válido para %s: «%s»", "invalid value for %s: “%s”"), key, SafeLine(WithoutCredentials(value)))
	}
	if reason != "" {
		msg += ": " + AIReasonText(reason, 0, nil)
	}
	return msg
}

// AIOff says the AI summary is off and how to turn it on.
func AIOff() string {
	return tr(
		"El resumen con IA está apagado. Para usarlo, configura una API compatible con OpenAI:\n  skillhub settings set ai_base_url https://api.example.com/v1\n  skillhub settings set ai_model <modelo>\n  skillhub settings set ai_key_env <VARIABLE>   (opcional: el nombre de la variable con la clave)\n",
		"The AI summary is off. To use it, configure an OpenAI-compatible API:\n  skillhub settings set ai_base_url https://api.example.com/v1\n  skillhub settings set ai_model <model>\n  skillhub settings set ai_key_env <VARIABLE>   (optional: the name of the variable that holds the key)\n",
	)
}

// TUIAIOff explains the AI being off.
func TUIAIOff() string {
	return tr(
		"El resumen con IA está apagado: configura ai_base_url y ai_model con skillhub settings set.",
		"The AI summary is off: set ai_base_url and ai_model with skillhub settings set.",
	)
}

// AINoticeTitle heads the first-time notice.
func AINoticeTitle() string {
	return tr("Resumen con IA: qué se envía y a dónde", "AI summary: what is sent and where")
}

// AINoticeLines are the first-time notice: the categories that are sent, the
// address and model they go to, and what skillhub cannot control.
func AINoticeLines(baseURL, model string) []string {
	return []string{
		tr("Por cada skill que pidas resumir se envía solo: su nombre, la descripción del frontmatter, los títulos y el primer párrafo de su SKILL.md (hasta 4 KiB).",
			"For each skill you ask to summarize, only this is sent: its name, the description of its frontmatter, the titles and the first paragraph of its SKILL.md (up to 4 KiB)."),
		fmt.Sprintf(tr("Dirección: %s/chat/completions · modelo: %s", "Address: %s/chat/completions · model: %s"),
			SafeLine(strings.TrimRight(baseURL, "/")), SafeLine(model)),
		tr("Va con curl y sin herramientas. La clave, si la configuraste, no se muestra ni se guarda.",
			"It goes through curl, with no tools. The key, if you configured one, is never shown nor saved."),
		tr("El servicio puede cobrarte por el uso, y un servicio local también puede reenviar los datos a otro lado.",
			"The service may charge you for the use, and a local service can also forward the data elsewhere."),
		tr("Este aviso se muestra una vez por dirección.", "This notice is shown once per address."),
	}
}

// AIBatchLine says how many skills a batch will send, before it is confirmed.
func AIBatchLine(n int) string {
	if n == 1 {
		return tr("Se resumirá 1 skill con IA: una petición, sin reintentos.", "1 skill will be summarized with AI: one request, no retries.")
	}
	return fmt.Sprintf(tr("Se resumirán %d skills con IA: una petición por skill, sin reintentos.",
		"%d skills will be summarized with AI: one request per skill, no retries."), n)
}

// AISummaryLine is a summary the AI gave, or one already saved (reused).
func AISummaryLine(name, summary string, reused bool) string {
	if reused {
		return fmt.Sprintf(tr("%s: %s\n(ya estaba guardado para este contenido e idioma; no se volvió a pedir)\n",
			"%s: %s\n(already saved for this content and language; not asked again)\n"), SafeLine(name), SafeLine(summary))
	}
	return fmt.Sprintf(tr("%s: %s\n(resumen con IA, guardado)\n", "%s: %s\n(AI summary, saved)\n"), SafeLine(name), SafeLine(summary))
}

// AIFailure says why a summary was not accepted; nothing was saved and the
// automatic line stays.
func AIFailure(name, reason string, status int, err error) string {
	return fmt.Sprintf(tr("No se pudo resumir %s: %s. No se guardó nada y queda la línea automática.",
		"Could not summarize %s: %s. Nothing was saved and the automatic line stays."), SafeLine(name), AIReasonText(reason, status, err))
}

// AIReasonText is the reason of a refused summary, from its stable code.
func AIReasonText(reason string, status int, err error) string {
	switch reason {
	case "bad_url":
		return tr("la dirección no está permitida (https, o http solo a 127.0.0.1 o [::1], sin credenciales)",
			"the address is not allowed (https, or http only to 127.0.0.1 or [::1], with no credentials)")
	case "endpoint_url":
		return tr("ai_base_url va solo la dirección base (por ejemplo https://api.example.com/v1), sin /chat/completions",
			"ai_base_url takes only the base address (for example https://api.example.com/v1), without /chat/completions")
	case "skill_outside":
		return tr("su SKILL.md apunta fuera de la carpeta de la skill, así que no se envía",
			"its SKILL.md points outside the folder of the skill, so it is not sent")
	case "settings_changed":
		return tr("los ajustes de la IA cambiaron desde que se mostraron; no se envió nada, vuelve a pedirlo",
			"the AI settings changed since they were shown; nothing was sent, ask again")
	case "bad_key_env":
		return tr("ai_key_env no es un nombre de variable válido", "ai_key_env is not a valid variable name")
	case "no_model":
		return tr("falta ai_model", "ai_model is missing")
	case "key_missing":
		return tr("la variable que nombra ai_key_env no tiene una clave", "the variable ai_key_env names holds no key")
	case "key_invalid":
		return tr("la clave tiene caracteres que no pueden ir en un encabezado", "the key has characters a header cannot carry")
	case "bad_input":
		return tr("el texto de la skill no se pudo preparar", "the text of the skill could not be prepared")
	case "curl_missing":
		return tr("no se pudo ejecutar curl", "curl could not run")
	case "timeout":
		return tr("el servicio tardó demasiado en responder", "the service took too long to answer")
	case "http_status":
		return fmt.Sprintf(tr("el servicio respondió con el error HTTP %d", "the service answered with HTTP error %d"), status)
	case "too_large":
		return tr("la respuesta es demasiado grande", "the answer is too large")
	case "tool_calls":
		return tr("el modelo intentó usar herramientas", "the model tried to use tools")
	case "truncated":
		return tr("la respuesta llegó incompleta", "the answer is incomplete")
	case "invalid_response":
		return tr("la respuesta no tiene la forma esperada", "the answer does not have the expected shape")
	case "invalid_summary":
		return tr("la frase no es una sola línea de texto simple de hasta 140 caracteres, sin enlaces ni Markdown",
			"the line is not a single plain line of up to 140 characters, with no links and no Markdown")
	case "failed":
		return tr("curl falló", "curl failed")
	}
	if err != nil {
		return SafeLine(err.Error())
	}
	return tr("error desconocido", "unknown error")
}

// AIBatchDone closes a batch that summarized every pending skill.
func AIBatchDone(n int) string {
	return fmt.Sprintf(tr("Listo: %d skills resumidas con IA.", "Done: %d skills summarized with AI."), n)
}

// AIBatchStopped closes a batch that stopped at a failure: there are no
// retries, and running it again goes on with the ones left.
func AIBatchStopped(done, total int) string {
	return fmt.Sprintf(tr("Se detuvo tras %d de %d skills, sin reintentos. Vuelve a pedirlo para seguir con las que faltan.",
		"Stopped after %d of %d skills, with no retries. Ask again to go on with the ones left."), done, total)
}

// TUIAISummarizing is the status while one skill is asked for.
func TUIAISummarizing(name string) string {
	return fmt.Sprintf(tr("Resumiendo %s con IA…", "Summarizing %s with AI…"), SafeLine(name))
}

// TUIAIBatchRunning is the status while a batch runs.
func TUIAIBatchRunning(n int) string {
	return fmt.Sprintf(tr("Resumiendo %d skills con IA…", "Summarizing %d skills with AI…"), n)
}

// TUIAISummary is the status after one summary, new or reused.
func TUIAISummary(name, summary string, reused bool) string {
	if reused {
		return fmt.Sprintf(tr("%s ya tenía un resumen con IA (no se volvió a pedir): %s", "%s already had an AI summary (not asked again): %s"), SafeLine(name), SafeLine(summary))
	}
	return fmt.Sprintf(tr("Resumen con IA de %s: %s", "AI summary of %s: %s"), SafeLine(name), SafeLine(summary))
}

// TUIAIBatchCanceled closes a batch the user cancelled: what was saved stays.
func TUIAIBatchCanceled(done, total int) string {
	return fmt.Sprintf(tr("Cancelado tras %d de %d skills; lo ya resumido queda guardado.",
		"Canceled after %d of %d skills; what was summarized stays saved."), done, total)
}

// TUIAIAllDone is the status of n when no skill is pending.
func TUIAIAllDone() string {
	return tr("Todas las skills ya tienen un resumen con IA; no se pidió nada.", "Every skill already has an AI summary; nothing was asked.")
}
