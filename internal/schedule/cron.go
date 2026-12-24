package schedule

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// cron es una expresión de 5 campos: minuto, hora, día del mes, mes y día de la semana
// (0 y 7 son domingo). Admite *, listas, rangos y pasos. Si se restringen a la vez el día del
// mes y el de la semana, basta con que se cumpla uno, como en cualquier cron.
//
// Con el cambio de hora no se pierde ni se repite nada: lo que caía en la hora que no existe
// se ejecuta justo después, y lo que cae en la hora repetida, solo la primera vez. La
// excepción es la hora «*», que sigue corriendo a su ritmo durante la hora repetida.
type cron struct {
	minutes, hours, days, months, weekdays []int
	everyHour, everyDay, everyWeekday      bool
}

// Un 29 de febrero puede tardar hasta 8 años en llegar.
const cronHorizonDays = 8*366 + 1

var errCron = errors.New("no es una expresión cron válida: escribe 5 campos, por ejemplo «0 4 * * *»")

func parseCron(text string) (*cron, error) {
	fields := strings.Fields(text)
	if len(fields) != 5 || len(text) > 200 {
		return nil, errCron
	}
	c := &cron{everyHour: fields[1] == "*", everyDay: strings.HasPrefix(fields[2], "*"), everyWeekday: strings.HasPrefix(fields[4], "*")}
	for i, f := range []struct {
		into     *[]int
		min, max int
	}{{&c.minutes, 0, 59}, {&c.hours, 0, 23}, {&c.days, 1, 31}, {&c.months, 1, 12}, {&c.weekdays, 0, 7}} {
		values, err := parseField(fields[i], f.min, f.max)
		if err != nil {
			return nil, err
		}
		*f.into = values
	}
	if slices.Contains(c.weekdays, 7) {
		c.weekdays = append([]int{0}, c.weekdays...)
	}
	if c.next(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.UTC).IsZero() {
		return nil, errors.New("esa fecha no llega nunca")
	}
	return c, nil
}

func parseField(text string, lowest, highest int) ([]int, error) {
	var out []int
	for part := range strings.SplitSeq(text, ",") {
		span, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := number(stepText)
			if err != nil || n < 1 || n > highest {
				return nil, errCron
			}
			step = n
		}
		from, to := lowest, highest
		if span != "*" {
			a, b, isRange := strings.Cut(span, "-")
			var err error
			if from, err = number(a); err != nil {
				return nil, errCron
			}
			switch {
			case isRange:
				if to, err = number(b); err != nil {
					return nil, errCron
				}
			case !hasStep:
				to = from
			}
		}
		if from < lowest || to > highest || from > to {
			return nil, errCron
		}
		for n := from; n <= to; n += step {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// number solo admite dígitos: strconv aceptaría también «+5».
func number(s string) (int, error) {
	if s == "" || len(s) > 2 || strings.Trim(s, "0123456789") != "" {
		return 0, errCron
	}
	return strconv.Atoi(s)
}

func (c *cron) onDay(day time.Time) bool {
	if !slices.Contains(c.months, int(day.Month())) {
		return false
	}
	inMonth, inWeek := slices.Contains(c.days, day.Day()), slices.Contains(c.weekdays, int(day.Weekday()))
	if c.everyDay || c.everyWeekday {
		return inMonth && inWeek
	}
	return inMonth || inWeek
}

// next devuelve la primera vez estrictamente posterior a t, o cero si no hay.
func (c *cron) next(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	for range cronHorizonDays {
		if c.onDay(day) {
			if at := c.onDate(day, t, loc); !at.IsZero() {
				return at
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}
}

func (c *cron) onDate(day, after time.Time, loc *time.Location) time.Time {
	var best time.Time
	for _, h := range c.hours {
		for _, m := range c.minutes {
			for _, at := range wallTimes(day.Add(time.Duration(h)*time.Hour+time.Duration(m)*time.Minute), loc, c.everyHour) {
				if at.After(after) && (best.IsZero() || at.Before(best)) {
					best = at
				}
			}
		}
		if !best.IsZero() && !c.everyHour {
			return best
		}
	}
	return best
}

// wallTimes convierte una hora de reloj (escrita como si fuera UTC) en instantes reales. Hay
// uno normalmente; dos en la hora que se repite, y ahí solo se da el primero salvo que se
// pidan ambos. Si esa hora no existe, da el instante en que cambió el reloj.
func wallTimes(wall time.Time, loc *time.Location, both bool) []time.Time {
	_, before := wall.Add(-24 * time.Hour).In(loc).Zone()
	_, after := wall.Add(24 * time.Hour).In(loc).Zone()
	var out []time.Time
	for _, offset := range []int{max(before, after), min(before, after)} {
		at := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		if _, real := at.Zone(); real == offset {
			out = append(out, at)
		}
		if before == after {
			break
		}
	}
	switch {
	case len(out) == 0:
		start, _ := wall.Add(-time.Duration(before) * time.Second).In(loc).ZoneBounds()
		return []time.Time{start}
	case !both:
		return out[:1]
	}
	return out
}
