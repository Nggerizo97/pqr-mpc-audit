// Package sla computes legal response deadlines in Colombian business days
// (días hábiles): Monday to Friday excluding national holidays as defined by
// Ley 51 de 1983 ("Ley Emiliani") and the Easter-based religious holidays.
package sla

import (
	"sort"
	"sync"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// Bogota is Colombia's time zone. Colombia has not observed DST since 1993, so a
// fixed offset is exact and avoids depending on tzdata inside the Lambda image.
var Bogota = time.FixedZone("COT", -5*60*60)

// LegalBusinessDays is the statutory response term per legal type.
// Ley 1755 de 2015 art. 14:
//   - Petición general: 15 días hábiles
//   - Petición de documentos y de información (art. 14 núm. 1): 10 días hábiles
//   - Consulta a autoridades/entidades (art. 14 núm. 2): 30 días hábiles
// Ley 142 de 1994 art. 158 (peticiones, quejas, reclamos y recursos en servicios
// públicos: 15 días hábiles, after which silencio administrativo positivo applies).
var LegalBusinessDays = map[domain.LegalType]int{
	domain.LegalPeticion:           15,
	domain.LegalPeticionDocumentos: 10,
	domain.LegalConsulta:           30,
	domain.LegalQueja:              15,
	domain.LegalReclamo:            15,
	domain.LegalRecurso:            15,
}

// Holiday is one Colombian public holiday.
type Holiday struct {
	Date time.Time `json:"date"`
	Name string    `json:"name"`
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, Bogota) }

// EasterSunday returns Western Easter Sunday (anonymous Gregorian algorithm).
func EasterSunday(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return date(year, time.Month(month), day)
}

// nextMonday moves t to the following Monday unless it already is one (Ley Emiliani).
func nextMonday(t time.Time) time.Time {
	offset := (8 - int(t.Weekday())) % 7
	return t.AddDate(0, 0, offset)
}

// HolidaysForYear returns the 18 national holidays of a year, sorted by date.
func HolidaysForYear(year int) []Holiday {
	e := EasterSunday(year)
	hs := []Holiday{
		{date(year, time.January, 1), "Año Nuevo"},
		{nextMonday(date(year, time.January, 6)), "Día de los Reyes Magos"},
		{nextMonday(date(year, time.March, 19)), "Día de San José"},
		{e.AddDate(0, 0, -3), "Jueves Santo"},
		{e.AddDate(0, 0, -2), "Viernes Santo"},
		{date(year, time.May, 1), "Día del Trabajo"},
		{nextMonday(e.AddDate(0, 0, 39)), "Ascensión del Señor"},
		{nextMonday(e.AddDate(0, 0, 60)), "Corpus Christi"},
		{nextMonday(e.AddDate(0, 0, 68)), "Sagrado Corazón de Jesús"},
		{nextMonday(date(year, time.June, 29)), "San Pedro y San Pablo"},
		{date(year, time.July, 20), "Día de la Independencia"},
		{date(year, time.August, 7), "Batalla de Boyacá"},
		{nextMonday(date(year, time.August, 15)), "La Asunción de la Virgen"},
		{nextMonday(date(year, time.October, 12)), "Día de la Raza"},
		{nextMonday(date(year, time.November, 1)), "Todos los Santos"},
		{nextMonday(date(year, time.November, 11)), "Independencia de Cartagena"},
		{date(year, time.December, 8), "Inmaculada Concepción"},
		{date(year, time.December, 25), "Navidad"},
	}
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].Date.Before(hs[j].Date) })
	return hs
}

var (
	cacheMu sync.Mutex
	cache   = map[int]map[string]string{}
)

func holidaySet(year int) map[string]string {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if s, ok := cache[year]; ok {
		return s
	}
	s := map[string]string{}
	for _, h := range HolidaysForYear(year) {
		key := h.Date.Format("2006-01-02")
		if _, dup := s[key]; dup { // e.g. 2025-06-30: San Pedro and Sagrado Corazón
			s[key] += " / " + h.Name
		} else {
			s[key] = h.Name
		}
	}
	cache[year] = s
	return s
}

// HolidayName returns the holiday name for the Bogotá calendar day of t, or "".
func HolidayName(t time.Time) string {
	t = t.In(Bogota)
	return holidaySet(t.Year())[t.Format("2006-01-02")]
}

// IsBusinessDay reports whether the Bogotá calendar day of t is a día hábil.
func IsBusinessDay(t time.Time) bool {
	t = t.In(Bogota)
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return HolidayName(t) == ""
}

func startOfDay(t time.Time) time.Time {
	t = t.In(Bogota)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Bogota)
}

// AddBusinessDays returns the end (23:59:59 Bogotá) of the n-th business day
// after the filing instant. The term starts counting on the day after filing,
// as is the rule for administrative terms in Colombia.
func AddBusinessDays(filed time.Time, n int) time.Time {
	d := startOfDay(filed)
	for counted := 0; counted < n; {
		d = d.AddDate(0, 0, 1)
		if IsBusinessDay(d) {
			counted++
		}
	}
	return d.Add(24*time.Hour - time.Second)
}

// BusinessDaysBetween counts business days in the half-open interval (from, to]
// by Bogotá calendar day. It is negative when to is before from.
func BusinessDaysBetween(from, to time.Time) int {
	a, b := startOfDay(from), startOfDay(to)
	sign := 1
	if b.Before(a) {
		a, b, sign = b, a, -1
	}
	n := 0
	for d := a.AddDate(0, 0, 1); !d.After(b); d = d.AddDate(0, 0, 1) {
		if IsBusinessDay(d) {
			n++
		}
	}
	return sign * n
}

// Deadline is the computed legal term for a case.
type Deadline struct {
	BusinessDays int       `json:"businessDays"`
	DueAt        time.Time `json:"dueAt"`
	Basis        string    `json:"basis"`
}

// FirstCountedBusinessDay returns the Bogotá calendar day on which the legal SLA
// clock begins counting (the first business day strictly after the filing date;
// weekend and holiday filings automatically roll forward to the next business day).
func FirstCountedBusinessDay(filed time.Time) time.Time {
	d := startOfDay(filed)
	for {
		d = d.AddDate(0, 0, 1)
		if IsBusinessDay(d) {
			return d
		}
	}
}

// CalendarDaysBetween returns the difference in Bogotá calendar days between
// from and to (inclusive of to's day, exclusive of from's day: e.g. Mon -> Tue = 1).
func CalendarDaysBetween(from, to time.Time) int {
	a, b := startOfDay(from), startOfDay(to)
	au := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	bu := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(bu.Sub(au) / (24 * time.Hour))
}

// ComputeDeadline picks the stricter of the statutory term and the area's
// internal SLA, and returns the due instant.
func ComputeDeadline(filed time.Time, lt domain.LegalType, areaSLA int) Deadline {
	legal, ok := LegalBusinessDays[lt]
	if !ok {
		legal = 15
	}
	basis := "Ley 1755/2015 art. 14 y Ley 142/1994 art. 158"
	switch lt {
	case domain.LegalPeticionDocumentos:
		basis = "Ley 1755/2015 art. 14 núm. 1 (petición de documentos e información: 10 días hábiles)"
	case domain.LegalConsulta:
		basis = "Ley 1755/2015 art. 14 núm. 2 (consulta: 30 días hábiles)"
	}
	days := legal
	if areaSLA > 0 && areaSLA < legal {
		days, basis = areaSLA, "SLA interno del área (más estricto que el legal)"
	}
	return Deadline{BusinessDays: days, DueAt: AddBusinessDays(filed, days), Basis: basis}
}
