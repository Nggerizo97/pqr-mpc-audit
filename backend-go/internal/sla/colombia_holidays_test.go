package sla

import (
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func ymd(t time.Time) string { return t.In(Bogota).Format("2006-01-02") }

func TestEaster(t *testing.T) {
	want := map[int]string{2024: "2024-03-31", 2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28"}
	for y, w := range want {
		if got := ymd(EasterSunday(y)); got != w {
			t.Errorf("Easter %d = %s want %s", y, got, w)
		}
	}
}

func TestHolidays2026(t *testing.T) {
	want := []string{
		"2026-01-01", "2026-01-12", "2026-03-23", "2026-04-02", "2026-04-03", "2026-05-01",
		"2026-05-18", "2026-06-08", "2026-06-15", "2026-06-29", "2026-07-20", "2026-08-07",
		"2026-08-17", "2026-10-12", "2026-11-02", "2026-11-16", "2026-12-08", "2026-12-25",
	}
	got := HolidaysForYear(2026)
	if len(got) != len(want) {
		t.Fatalf("got %d holidays", len(got))
	}
	for i, h := range got {
		if ymd(h.Date) != want[i] {
			t.Errorf("holiday %d (%s) = %s want %s", i, h.Name, ymd(h.Date), want[i])
		}
	}
}

func TestHolidays2025SharedMonday(t *testing.T) {
	// San Pedro y San Pablo (Sun 29 Jun) and Sagrado Corazón both land on Mon 30 Jun 2025.
	if name := HolidayName(date(2025, time.June, 30)); name != "Sagrado Corazón de Jesús / San Pedro y San Pablo" {
		t.Fatalf("got %q", name)
	}
	if IsBusinessDay(date(2025, time.June, 30)) {
		t.Fatal("2025-06-30 must not be a business day")
	}
}

func TestAddBusinessDays(t *testing.T) {
	cases := []struct {
		filed string
		n     int
		want  string
	}{
		// Filed Wed 9 Dec 2026; skips weekends, 25 Dec and 1 Jan 2027... and 11 Jan 2027 (Reyes).
		{"2026-12-09T10:00:00-05:00", 15, "2026-12-31"},
		{"2026-12-09T10:00:00-05:00", 16, "2027-01-04"},
		// Filed Wed 1 Apr 2026: Holy Thursday and Good Friday are skipped.
		{"2026-04-01T09:00:00-05:00", 1, "2026-04-06"},
		// Filed on a Saturday: counting starts Monday.
		{"2026-03-14T12:00:00-05:00", 1, "2026-03-16"},
		// Filed late Friday UTC that is still Friday in Bogotá.
		{"2026-03-21T03:00:00Z", 1, "2026-03-24"}, // Fri 20 Mar COT; Mon 23 Mar is San José
	}
	for _, c := range cases {
		filed, _ := time.Parse(time.RFC3339, c.filed)
		got := AddBusinessDays(filed, c.n)
		if ymd(got) != c.want {
			t.Errorf("AddBusinessDays(%s,%d)=%s want %s", c.filed, c.n, ymd(got), c.want)
		}
		if got.In(Bogota).Hour() != 23 {
			t.Errorf("deadline should be end of day, got %s", got)
		}
	}
}

func TestBusinessDaysBetweenAndDeadline(t *testing.T) {
	from := date(2026, time.December, 9)
	if n := BusinessDaysBetween(from, date(2026, time.December, 31)); n != 15 {
		t.Fatalf("got %d", n)
	}
	if n := BusinessDaysBetween(date(2026, time.December, 31), from); n != -15 {
		t.Fatalf("got %d", n)
	}
	d := ComputeDeadline(from, domain.LegalReclamo, 10)
	if d.BusinessDays != 10 || ymd(d.DueAt) != "2026-12-23" {
		t.Fatalf("got %+v", d)
	}
	if d := ComputeDeadline(from, domain.LegalPeticion, 30); d.BusinessDays != 15 {
		t.Fatalf("legal term must cap a looser area SLA, got %+v", d)
	}
	if d := ComputeDeadline(from, domain.LegalPeticionDocumentos, 15); d.BusinessDays != 10 || ymd(d.DueAt) != "2026-12-23" {
		t.Fatalf("PETICION_DOCUMENTOS must cap at 10 business days, got %+v", d)
	}
	if d := ComputeDeadline(from, domain.LegalConsulta, 0); d.BusinessDays != 30 {
		t.Fatalf("CONSULTA must use 30 business days, got %+v", d)
	}
	// Filing on a holiday (2026-12-08) starts counting on 2026-12-09.
	if got := ymd(FirstCountedBusinessDay(date(2026, time.December, 8))); got != "2026-12-09" {
		t.Fatalf("FirstCountedBusinessDay(holiday) = %s, want 2026-12-09", got)
	}
	// Late-night Bogotá timestamp to end-of-day deadline counts calendar dates accurately.
	late, _ := time.Parse(time.RFC3339, "2026-12-09T23:30:00-05:00")
	due := AddBusinessDays(late, 15)
	if got := CalendarDaysBetween(late, due); got != 22 {
		t.Fatalf("CalendarDaysBetween = %d, want 22", got)
	}
}
