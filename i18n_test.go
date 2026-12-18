package main

import "testing"

func TestLanguagesHaveSameKeys(t *testing.T) {
	for _, a := range languages {
		for _, b := range languages {
			for k := range messages[a] {
				if _, ok := messages[b][k]; !ok {
					t.Errorf("key %q in %s missing in %s", k, a, b)
				}
			}
		}
	}
}

func TestFallback(t *testing.T) {
	setLang("es")
	defer setLang("en")
	if T("nonexistent.key") != "nonexistent.key" {
		t.Fatal("unknown key should return itself")
	}
}
