package models

import "testing"

func TestInitials(t *testing.T) {
	casos := []struct {
		nome     string
		esperado string
	}{
		{"", ""},
		{"   ", ""},
		{"Ana", "AN"},
		{"a", "A"},
		{"ab", "AB"},
		{"Administrador", "AD"},
		{"João Silva", "JS"},
		{"José Maria", "JM"},
		{"João", "JO"},
		{"Ñandú", "NA"},
		{"Maria da Silva Souza", "MS"},
		{"  Carlos   Eduardo  ", "CE"},
		{"Érica Ângela", "EA"},
		{"Ana Çelia", "AC"},
		{"Administrador 2", "A2"},
	}
	for _, c := range casos {
		if got := Initials(c.nome); got != c.esperado {
			t.Errorf("Initials(%q) = %q, esperado %q", c.nome, got, c.esperado)
		}
	}
}
