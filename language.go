package main

import (
	"embed"
	"encoding/json"
	"strings"
)

const appName = "Calendar Wallpapers"

// Language of the window: a code from languages.
var language = "en"

type languageInfo struct {
	code, name string
	windowsID  uint16 // primary language identifier
}

// languages in the order shown to the user.
var languages = []languageInfo{
	{"en", "English", 0x09}, {"pl", "Polski", 0x15}, {"de", "Deutsch", 0x07}, {"es", "Español", 0x0A},
	{"fr", "Français", 0x0C}, {"it", "Italiano", 0x10}, {"pt", "Português", 0x16}, {"tr", "Türkçe", 0x1F},
	{"vi", "Tiếng Việt", 0x2A}, {"uk", "Українська", 0x22}, {"ru", "Русский", 0x19}, {"ar", "العربية", 0x01},
	{"fa", "فارسی", 0x29}, {"ur", "اردو", 0x20}, {"hi", "हिन्दी", 0x39}, {"bn", "বাংলা", 0x45},
	{"zh", "简体中文", 0x04}, {"ja", "日本語", 0x11}, {"ko", "한국어", 0x12},
}

// Each file maps English texts to one language. English and Polish are given
// directly in the code.
//
//go:embed translations/*.json
var translationFiles embed.FS

var translation map[string]string // texts of the current language

func loadTranslation(code string) (map[string]string, error) {
	b, err := translationFiles.ReadFile("translations/" + code + ".json")
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	return m, json.Unmarshal(b, &m)
}

func setLanguage(code string) {
	language, translation = "en", nil
	for _, l := range languages {
		if l.code == code {
			language = code
		}
	}
	if language != "en" && language != "pl" {
		translation, _ = loadTranslation(language)
	}
}

func languageName(code string) string {
	for _, l := range languages {
		if l.code == code {
			return l.name
		}
	}
	return code
}

func rightToLeft() bool { return language == "ar" || language == "fa" || language == "ur" }

// tr picks the text in the current language. Line breaks at both ends are not
// part of the translated text.
func tr(pl, en string) string {
	if language == "pl" {
		return pl
	}
	key := strings.Trim(en, "\n")
	if t, found := translation[key]; found {
		return strings.Replace(en, key, t, 1)
	}
	return en
}
