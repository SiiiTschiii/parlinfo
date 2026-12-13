package parlamentch

import "testing"

func TestShortProposal(t *testing.T) {
	for in, want := range map[string]string{
		"Der Bundesrat beantragt die Ablehnung der Motion.":         "Ablehnung",
		"Der Bundesrat beantragt die Annahme des Postulates.":       "Annahme",
		"Le Conseil fédéral propose d'accepter la motion.":          "Adoption",
		"Il Consiglio federale propone di respingere il postulato.": "Respingere",
		"Ablehnung":           "Ablehnung",
		"Annahme (teilweise)": "Annahme (teilweise)",
	} {
		if got := shortProposal(in); got != want {
			t.Errorf("shortProposal(%q) = %q, want %q", in, got, want)
		}
	}
}
