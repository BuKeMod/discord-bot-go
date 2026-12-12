package hello

import "personal-discord-bot/internal/feature"

func New(_ feature.Dependencies) feature.Module {
	return feature.Text("hello", "utility", "Say hello", "สวัสดีครับ!")
}
