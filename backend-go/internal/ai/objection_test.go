package ai

import (
	"strings"
	"testing"
)

func TestReviewObjectionHeuristic(t *testing.T) {
	f := ReviewObjectionHeuristic(ObjectionInput{
		PriorResponse: "Se anuló la factura duplicada de octubre y se programó la reparación de la filtración del techo.",
		Objection:     "La factura duplicada sigue apareciendo. Además nadie ha respondido por el daño en mi vehículo dentro del parqueadero. Gracias.",
	})
	if len(f.UnresolvedPoints) != 1 || !strings.Contains(f.UnresolvedPoints[0], "vehículo") {
		t.Fatalf("points: %+v", f)
	}
	draft := SupplementalDraft("PQR-2026-00001", "Cobro", f)
	if !strings.Contains(draft, "1. **Además nadie ha respondido") || !strings.Contains(draft, RemitterPlaceholder) {
		t.Fatalf("draft:\n%s", draft)
	}
}

func TestNormalizeFindingsCapsAndDedupes(t *testing.T) {
	pts := []string{"a punto", "A PUNTO", ""}
	for i := 0; i < 20; i++ {
		pts = append(pts, "punto "+strings.Repeat("x", i+1))
	}
	f := NormalizeFindings(ObjectionFindings{UnresolvedPoints: pts, Summary: "ok"})
	if len(f.UnresolvedPoints) != 8 || f.UnresolvedPoints[0] != "a punto" || f.UnresolvedPoints[1] == "A PUNTO" {
		t.Fatalf("%+v", f.UnresolvedPoints)
	}
}
