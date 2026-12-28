package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
)

// Versions 1-4 were called "Tapety z kalendarzem" and stored their settings
// under Polish names. This file reads those settings and recognizes wallpapers
// made by those versions, so that updating keeps everything in place.

const legacyMarker = "TapetyZKalendarzem"

var (
	legacyPNG  = pngChunk("tEXt", append([]byte("Software\x00"), legacyMarker...))
	legacyJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xFE, 0, byte(len(legacyMarker) + 2)}, legacyMarker...)
)

func isLegacyFile(start []byte) bool {
	return bytes.HasPrefix(start, legacyJPEG) || (len(start) > pngPrefix && bytes.HasPrefix(start[pngPrefix:], legacyPNG))
}

var legacyKeys = map[string]string{
	"Foldery": "Folders", "Usuwaj": "CleanUp", "Minuty": "Minutes", "Ikona": "TrayIcon",
	"Jezyk": "Language", "Motyw": "Theme", "Gotowe": "Output", "Kal": "Calendar",
	"Wstecz": "MonthsBack", "Naprzod": "MonthsAhead", "Tryb": "Mode", "Skala": "Scale",
	"Pozycje": "Positions", "Miesiac": "Offset", "Kolumna": "Column", "Wiersz": "Row",
	"Niedziela": "SundayFirst", "Ramki": "DayFrames", "Wspolny": "Shared", "Style": "Styles", "Krycie": "Opacity",
}

var legacyValues = map[string]string{
	"jasny": themeLight, "ciemny": themeDark,
	"pion": layoutStacked, "poziom": layoutSide, "wlasny": layoutCustom,
	"kwadrat": framesSquare, "zaokraglone": framesRounded, "kolo": framesCircle, "kratka": framesGrid,
}

// convertLegacySettings translates a settings file of versions 1-4.
func convertLegacySettings(data []byte) (userSettings, error) {
	u := defaultSettings()
	var old map[string]any
	if err := json.Unmarshal(data, &old); err != nil {
		return u, err
	}
	b, err := json.Marshal(translateLegacy(old, ""))
	if err != nil {
		return u, err
	}
	if err := json.Unmarshal(b, &u); err != nil {
		return u, err
	}
	if u.Language == "" { // versions 1-3 were only in Polish
		u.Language = "pl"
	}
	if u.Output == "" {
		u.Output = filepath.Join("Tapety z kalendarzem", "Gotowe tapety")
	}
	return u, nil
}

func translateLegacy(v any, key string) any {
	switch t := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, x := range t {
			if n, ok := legacyKeys[k]; ok {
				k = n
			}
			m[k] = translateLegacy(x, k)
		}
		return m
	case []any:
		if key == "Folders" {
			return t
		}
		for i := range t {
			t[i] = translateLegacy(t[i], key)
		}
	case string:
		if n, ok := legacyValues[t]; ok && (key == "Theme" || key == "Mode" || key == "DayFrames") {
			return n
		}
	}
	return v
}
