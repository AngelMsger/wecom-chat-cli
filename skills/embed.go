// Package skills embeds the companion document shipped by both release formats.
package skills

import _ "embed"

//go:embed wecom-chat/SKILL.md
var Document string
