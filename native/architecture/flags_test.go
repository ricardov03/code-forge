package architecture

import (
	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/packs"
	"testing"
)

func TestB834AllInterviewFlags(t *testing.T) {
	for _, key := range packs.KnownFlags() {
		t.Run(key, func(t *testing.T) {
			name, value := key, "enabled"
			switch key {
			case "inertia", "vue", "react", "livewire":
				name, value = "frontend", key
			case "primevue":
				name, value = "UI library", "PrimeVue"
			case "mobile", "api":
				name = "mobile/API"
			case "multi_tenant":
				name = "tenant"
			}
			rows := []archdoc.Decision{{Decision: name, Choice: value, Status: "accepted"}}
			if !Flags(rows)[key] {
				t.Fatalf("%s did not map to %s", name, key)
			}
			rows[0].Choice = "none"
			if Flags(rows)[key] {
				t.Fatal("disabled decision selected flag")
			}
			rows[0].Choice = value
			rows[0].Status = "superseded"
			if Flags(rows)[key] {
				t.Fatal("superseded decision selected flag")
			}
		})
	}
}
