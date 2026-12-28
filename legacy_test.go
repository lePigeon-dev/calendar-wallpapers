package main

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestConvertLegacySettings(t *testing.T) {
	u, err := convertLegacySettings([]byte(`{"Foldery":["C:\\pion"],"Usuwaj":false,"Auto":true,"Minuty":45,"Ikona":false,
		"Jezyk":"en","Motyw":"ciemny","Gotowe":"X","Kal":{"Wstecz":2,"Naprzod":3,"Tryb":"wlasny","Skala":90,
		"Pozycje":[{"Miesiac":-1,"Kolumna":2,"Wiersz":1}],"Niedziela":true,"Ramki":"kolo",
		"Wspolny":{"R":1,"G":2,"B":3,"Krycie":4},"Style":{"-1":{"R":5,"G":6,"B":7,"Krycie":8}}}}`))
	want := defaultSettings()
	want.Folders, want.CleanUp, want.Minutes, want.TrayIcon = []string{`C:\pion`}, false, 45, false
	want.Language, want.Theme, want.Output = "en", themeDark, "X"
	c := &want.Calendar
	c.MonthsBack, c.MonthsAhead, c.Mode, c.Scale, c.Positions = 2, 3, layoutCustom, 90, []position{{-1, 2, 1}}
	c.WeekStart, c.DayFrames, c.Shared, c.Styles = time.Sunday, framesCircle, &monthStyle{1, 2, 3, 4}, map[int]monthStyle{-1: {5, 6, 7, 8}}
	if err != nil || !reflect.DeepEqual(u, want) {
		t.Fatalf("got %+v, %v", u, err)
	}
	u, _ = convertLegacySettings([]byte(`{"Foldery":["a"]}`)) // version 1
	if u.Language != "pl" || u.Minutes != 15 || u.Output != filepath.Join("Tapety z kalendarzem", "Gotowe tapety") {
		t.Fatalf("got %+v", u)
	}
}
