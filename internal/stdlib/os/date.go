package oslib

// The date core mirrors loslib.c's struct-tm layer: os_date's strftime loop
// (loslib.c:323-341), the C99 LUA_STRFTIMEOPTIONS specifier set, checkoption's
// validation, and the int32 tm_year representability boundary behind the
// "date result cannot be represented in this installation" error. setAllFields
// is shared with os_time's write-back (time.go).

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// C-locale name tables (golua54 has no locale layer — the rendering is always
// the C locale's, matching the official run under LC_ALL=C).
var (
	weekdayAbbr = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	weekdayFull = [...]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	monthAbbr   = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun",
		"Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthFull = [...]string{"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"}
)

// strftimeOpts1 is the C99 one-char LUA_STRFTIMEOPTIONS block (loslib.c:39).
// Note the block carries no 'E' or 'O' — those appear only as the first char of
// the two-char blocks below, which is why a bare "%E"/"%O" is an invalid
// specifier (probe o16).
const strftimeOpts1 = "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%"

// strftimeOpts2 is the two-char E and O blocks (loslib.c:40). The official
// scans them with oplen=2 once past the '|' separator; in the C locale the
// modifier is the identity of its base (renderSpec strips the prefix).
const strftimeOpts2 = "EcECExEXEyEY" + "OdOeOHOIOmOMOSOuOUOVOwOWOy"

// osDateNative mirrors os_date (loslib.c:304-343): optlstring(1, "%c") format,
// opt(l_checktime, 2, time(NULL)) time, '!' selects UTC (gmtime), else localtime.
// The "*t" form builds the nine-field table (setAllFields); any other format
// runs the strftime loop. A NULL gmtime/localtime (int32 tm_year overflow) is
// the representability error.
func osDateNative(L *runtime.State) (int, error) {
	format, err := optString(L, 1, "%c", "os.date")
	if err != nil {
		return 0, err
	}
	var sec int64
	v, ok := stackArg(L, 2)
	if !ok || v.IsNil() {
		sec = time.Now().Unix() // time(NULL)
	} else {
		sec, err = checkInteger(L, 2, "os.date")
		if err != nil {
			return 0, err
		}
	}

	isUTC := false
	fmtStr := format
	if len(fmtStr) > 0 && fmtStr[0] == '!' {
		isUTC = true
		fmtStr = fmtStr[1:]
	}

	// Representability (the official's stm == NULL arm). Go's time.Unix wraps
	// internally for seconds within unixSepoch of the int64 limits — guard those
	// explicitly; they are far beyond the int32 tm_year range anyway.
	if !timeRepresentable(sec) {
		return 0, raiseError(L, "date result cannot be represented in this installation")
	}
	var t time.Time
	if isUTC {
		t = time.Unix(sec, 0).UTC()
	} else {
		t = time.Unix(sec, 0)
	}
	if !dateRepresentable(t) {
		return 0, raiseError(L, "date result cannot be represented in this installation")
	}

	if fmtStr == "*t" {
		tbl := table.New()
		if err := setAllFields(L, tbl, t); err != nil {
			return 0, err
		}
		return 1, L.Push(tbl.Wrap())
	}
	rendered, err := formatStrftime(L, fmtStr, t, isUTC)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(L.NewString(rendered))
}

// timeRepresentable guards the int64 range where Go's time.Unix would wrap
// internally (unixSepoch seconds separate the Unix epoch from Go's year-1
// reference). Those seconds sit far beyond the int32 tm_year representable
// range, where the official's gmtime/localtime also answer NULL.
func timeRepresentable(sec int64) bool {
	const unixSepoch = 62135596800 // seconds from year 1 to 1970 (UTC)
	return sec <= math.MaxInt64-unixSepoch && sec >= math.MinInt64+unixSepoch
}

// dateRepresentable mirrors the official's int32 tm_year boundary: the year
// must satisfy tm_year = year - 1900 within [INT_MIN, INT_MAX]. Probe o17
// calibrates it (6.5e16 -> year 2059769972 OK; 6.8e16 errors; -6e16 OK; -7e16
// errors). Go's time.Unix does not overflow for these values, so the check is
// explicit.
func dateRepresentable(t time.Time) bool {
	tmYear := int64(t.Year()) - 1900
	return tmYear >= math.MinInt32 && tmYear <= math.MaxInt32
}

// formatStrftime mirrors os_date's strftime loop (loslib.c:323-341): literal
// chars copy through; each '%' validates + renders a conversion specifier.
// isUTC selects %Z's rendering (the official's gmtime arm answers "GMT";
// localtime answers the zone abbreviation).
func formatStrftime(L *runtime.State, format string, t time.Time, isUTC bool) (string, error) {
	var b strings.Builder
	for i := 0; i < len(format); {
		if format[i] != '%' {
			b.WriteByte(format[i])
			i++
			continue
		}
		spec, next, ok := dateCheckOption(format, i+1)
		if !ok {
			// The official's conv (luaL_argerror's message) reads to the format's
			// NUL: the text carries ALL remaining format chars after the bad '%'.
			return "", argError(L, 1, "os.date",
				"invalid conversion specifier '%"+format[i+1:]+"'")
		}
		b.WriteString(renderSpec(t, isUTC, spec))
		i = next
	}
	return b.String(), nil
}

// dateCheckOption mirrors checkoption (loslib.c:274-290): validate the
// conversion specifier at format[i:] (i is the index after '%'). The official
// scans the one-char block first (oplen=1), then the E/O two-char blocks
// (oplen=2) once past the '|'. Returns the matched specifier and the index
// after it; ok is false when nothing matches (the caller raises).
func dateCheckOption(format string, i int) (string, int, bool) {
	if i >= len(format) {
		return "", i, false
	}
	if strings.IndexByte(strftimeOpts1, format[i]) >= 0 {
		return format[i : i+1], i + 1, true
	}
	if i+1 < len(format) {
		if two := format[i : i+2]; strings.Contains(strftimeOpts2, two) {
			return two, i + 2, true
		}
	}
	return "", i, false
}

// renderSpec renders one conversion specifier for t. The E/O two-char forms are
// the identity of their base in the C locale (strip the prefix, render the
// base). isUTC selects %Z's rendering. The rendering map is pinned by the
// official captures (o4/o5/o12/o14/o16/o17, UTC t=1700000000 and friends).
func renderSpec(t time.Time, isUTC bool, spec string) string {
	if len(spec) == 2 {
		spec = spec[1:] // E/O modifier: identity with the base in the C locale
	}
	year := t.Year()
	hour := t.Hour()
	h12 := hour % 12
	if h12 == 0 {
		h12 = 12
	}
	ampm := "AM"
	if hour >= 12 {
		ampm = "PM"
	}

	switch spec {
	case "a":
		return weekdayAbbr[int(t.Weekday())]
	case "A":
		return weekdayFull[int(t.Weekday())]
	case "b", "h":
		return monthAbbr[int(t.Month())-1]
	case "B":
		return monthFull[int(t.Month())-1]
	case "c":
		// C locale: "%a %b %e %H:%M:%S %Y" (%e space-pads the day).
		return fmt.Sprintf("%s %s %2d %02d:%02d:%02d %d",
			weekdayAbbr[int(t.Weekday())], monthAbbr[int(t.Month())-1],
			t.Day(), hour, t.Minute(), t.Second(), year)
	case "C":
		return fmt.Sprintf("%02d", year/100)
	case "d":
		return fmt.Sprintf("%02d", t.Day())
	case "D", "x":
		return fmt.Sprintf("%02d/%02d/%02d", int(t.Month()), t.Day(), year%100)
	case "e":
		return fmt.Sprintf("%2d", t.Day())
	case "F":
		return fmt.Sprintf("%d-%02d-%02d", year, int(t.Month()), t.Day())
	case "g":
		isoYear, _ := t.ISOWeek()
		return fmt.Sprintf("%02d", isoYear%100)
	case "G":
		isoYear, _ := t.ISOWeek()
		return strconv.Itoa(isoYear)
	case "H":
		return fmt.Sprintf("%02d", hour)
	case "I":
		return fmt.Sprintf("%02d", h12)
	case "j":
		return fmt.Sprintf("%03d", t.YearDay())
	case "m":
		return fmt.Sprintf("%02d", int(t.Month()))
	case "M":
		return fmt.Sprintf("%02d", t.Minute())
	case "n":
		return "\n"
	case "p":
		return ampm
	case "r":
		return fmt.Sprintf("%02d:%02d:%02d %s", h12, t.Minute(), t.Second(), ampm)
	case "R":
		return fmt.Sprintf("%02d:%02d", hour, t.Minute())
	case "S":
		return fmt.Sprintf("%02d", t.Second())
	case "t":
		return "\t"
	case "T", "X":
		return fmt.Sprintf("%02d:%02d:%02d", hour, t.Minute(), t.Second())
	case "u":
		return strconv.Itoa(((int(t.Weekday()) + 6) % 7) + 1)
	case "U":
		return fmt.Sprintf("%02d", weekNumberU(t))
	case "V":
		_, week := t.ISOWeek()
		return fmt.Sprintf("%02d", week)
	case "w":
		return strconv.Itoa(int(t.Weekday()))
	case "W":
		return fmt.Sprintf("%02d", weekNumberW(t))
	case "y":
		return fmt.Sprintf("%02d", year%100)
	case "Y":
		return strconv.Itoa(year)
	case "z":
		if isUTC && !platform.DateGmtimeOffsetIsZero {
			// macOS strftime quirk: the gmtime arm (tm_gmtoff == 0) falls
			// back to the C `timezone` global — the zone's STANDARD-time
			// offset, t-independent (platform.DateGmtimeOffsetIsZero doc;
			// C probe 2026-12-20). Reproduce it so the differential stays
			// byte-exact against the official mac build; glibc answers
			// "+0000" (t is UTC here, so the local arm below renders that).
			return formatOffset(standardTimeOffsetSeconds())
		}
		return t.Format("-0700")
	case "Z":
		if isUTC {
			return platform.DateGmtimeZoneName // the official's gmtime arm
		}
		return t.Format("MST")
	case "%":
		return "%"
	}
	return spec // unreachable: dateCheckOption only admits valid specifiers
}

// standardTimeOffsetSeconds returns the process zone's standard-time offset
// (seconds east of UTC) — the value macOS strftime falls back to for the
// gmtime arm (the C `timezone` global, which stores seconds WEST). DST
// advances the clock by exactly one hour in every real zone, so the smaller
// of the January/July noon offsets is the standard side in both hemispheres
// (a zone without DST answers the same offset twice). Noon sampling avoids
// the transition instants (00:00-03:00 local); modern zones' rules are
// stable across the year, so the current year's probes pin the zone.
func standardTimeOffsetSeconds() int {
	year := time.Now().Year()
	_, janOff := time.Date(year, time.January, 1, 12, 0, 0, 0, time.Local).Zone()
	_, julOff := time.Date(year, time.July, 1, 12, 0, 0, 0, time.Local).Zone()
	if janOff < julOff {
		return janOff
	}
	return julOff
}

// formatOffset renders seconds east of UTC as strftime's %z (±HHMM; half-hour
// and 45-minute zones keep their minutes — historical sub-minute offsets are
// not a modern-zone concern).
func formatOffset(sec int) string {
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	return fmt.Sprintf("%s%02d%02d", sign, sec/3600, (sec%3600)/60)
}

// weekNumberU mirrors glibc's %U: the week number with Sunday as the first day
// of week 1 (days before the first Sunday are week 0). yday is 0-based, wday is
// Sunday=0. Pinned by the captures (%U=46 for 2023-11-14, a Tuesday).
func weekNumberU(t time.Time) int {
	yday := t.YearDay() - 1
	wday := int(t.Weekday())
	return (yday + 7 - wday) / 7
}

// weekNumberW mirrors glibc's %W: the week number with Monday as the first day
// of week 1 (days before the first Monday are week 0). Pinned by the captures
// (%W=46 for 2023-11-14).
func weekNumberW(t time.Time) int {
	yday := t.YearDay() - 1
	monday := (int(t.Weekday()) + 6) % 7 // Monday=0 ... Sunday=6
	return (yday + 7 - monday) / 7
}

// setAllFields mirrors setallfields (loslib.c:232-242): write the nine tm fields
// into the table from t. The official's setboolfield skips isdst when tm_isdst
// is negative (undefined); Go's time.Time always resolves DST, so isdst is
// always set here (a registered edge for zones where DST is indeterminate).
func setAllFields(L *runtime.State, tbl *table.Table, t time.Time) error {
	fields := []struct {
		key string
		val value.Value
	}{
		{"year", value.Int(int64(t.Year()))},
		{"month", value.Int(int64(int(t.Month())))},
		{"day", value.Int(int64(t.Day()))},
		{"hour", value.Int(int64(t.Hour()))},
		{"min", value.Int(int64(t.Minute()))},
		{"sec", value.Int(int64(t.Second()))},
		{"yday", value.Int(int64(t.YearDay()))},
		{"wday", value.Int(int64(int(t.Weekday()) + 1))},
		{"isdst", value.Bool(t.IsDST())},
	}
	for _, f := range fields {
		if err := tbl.Set(L.NewString(f.key), f.val); err != nil {
			return err
		}
	}
	return nil
}
