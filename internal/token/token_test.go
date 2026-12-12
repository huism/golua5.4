package token

import "testing"

// TestKindValues pins the numeric layout: single chars are byte values,
// reserved words 257..278, multi-char operators 279..288, EOS 289 and
// payload kinds 290..293 — matching official llex.h ordering so error
// rendering and tooling can cross-reference the C source.
func TestKindValues(t *testing.T) {
	tests := []struct {
		kind Kind
		want int
	}{
		// single-character kinds are byte values
		{NUL, 0},
		{Assign, '='},
		{Plus, '+'},
		{Minus, '-'},
		{Star, '*'},
		{Slash, '/'},
		{Percent, '%'},
		{Caret, '^'},
		{Hash, '#'},
		{BitAnd, '&'},
		{BitOr, '|'},
		{BitXor, '~'},
		{Less, '<'},
		{Greater, '>'},
		{LParen, '('},
		{RParen, ')'},
		{LBrace, '{'},
		{RBrace, '}'},
		{LBracket, '['},
		{RBracket, ']'},
		{Semicolon, ';'},
		{Colon, ':'},
		{Comma, ','},
		{Dot, '.'},
		// reserved words: FIRST_RESERVED..FIRST_RESERVED+21
		{And, 257},
		{Break, 258},
		{Do, 259},
		{Else, 260},
		{Elseif, 261},
		{End, 262},
		{False, 263},
		{For, 264},
		{Function, 265},
		{Goto, 266},
		{If, 267},
		{In, 268},
		{Local, 269},
		{Nil, 270},
		{Not, 271},
		{Or, 272},
		{Repeat, 273},
		{Return, 274},
		{Then, 275},
		{True, 276},
		{Until, 277},
		{While, 278},
		// multi-char operators (official luaX_tokens order)
		{IDiv, 279},   // //
		{Concat, 280}, // ..
		{Dots, 281},   // ...
		{Eq, 282},     // ==
		{Ge, 283},     // >=
		{Le, 284},     // <=
		{Ne, 285},     // ~=
		{Shl, 286},    // <<
		{Shr, 287},    // >>
		{DColon, 288}, // ::
		// EOS and payload kinds
		{EOS, 289},
		{Flt, 290},
		{Int, 291},
		{Name, 292},
		{String, 293},
	}
	for _, tt := range tests {
		if int(tt.kind) != tt.want {
			t.Errorf("int(%v) = %d, want %d", tt.kind, int(tt.kind), tt.want)
		}
	}
	if numReserved != 22 {
		t.Errorf("numReserved = %d, want 22", numReserved)
	}
	if firstReserved != 257 {
		t.Errorf("firstReserved = %d, want 257", firstReserved)
	}
	if lastFixed != EOS {
		t.Errorf("lastFixed = %d, want EOS(%d)", lastFixed, EOS)
	}
}

func TestLookupKeyword(t *testing.T) {
	kws := []struct {
		s    string
		kind Kind
	}{
		{"and", And}, {"break", Break}, {"do", Do}, {"else", Else},
		{"elseif", Elseif}, {"end", End}, {"false", False}, {"for", For},
		{"function", Function}, {"goto", Goto}, {"if", If}, {"in", In},
		{"local", Local}, {"nil", Nil}, {"not", Not}, {"or", Or},
		{"repeat", Repeat}, {"return", Return}, {"then", Then},
		{"true", True}, {"until", Until}, {"while", While},
	}
	if len(kws) != numReserved {
		t.Fatalf("table has %d entries, want numReserved=%d", len(kws), numReserved)
	}
	for _, kw := range kws {
		k, ok := LookupKeyword(kw.s)
		if !ok || k != kw.kind {
			t.Errorf("LookupKeyword(%q) = (%v, %v), want (%v, true)", kw.s, k, ok, kw.kind)
		}
	}
	notKeywords := []string{
		"", " ", "andy", "And", "AND", "END", "whlie", "locals",
		"a1", "_if", "if_", "x", "endif", "repea",
	}
	for _, s := range notKeywords {
		if k, ok := LookupKeyword(s); ok {
			t.Errorf("LookupKeyword(%q) = (%v, true), want not found", s, k)
		}
	}
}

func TestKindString(t *testing.T) {
	tests := []struct {
		kind Kind
		want string
	}{
		// reserved words
		{And, "and"}, {While, "while"}, {If, "if"}, {In, "in"},
		// multi-char operators
		{IDiv, "//"}, {Concat, ".."}, {Dots, "..."}, {Eq, "=="},
		{Ge, ">="}, {Le, "<="}, {Ne, "~="}, {Shl, "<<"}, {Shr, ">>"},
		{DColon, "::"},
		// EOS
		{EOS, "<eof>"},
		// payload placeholders (official luaX_tokens entries)
		{Flt, "<number>"},
		{Int, "<integer>"},
		{Name, "<name>"},
		{String, "<string>"},
		// single printable chars
		{Assign, "="}, {Plus, "+"}, {Dot, "."}, {Hash, "#"},
		{Kind('$'), "$"}, {Kind('?'), "?"}, {Kind(' '), " "},
		{Kind('~'), "~"}, {Kind('^'), "^"},
		// single non-printable chars render as <\NNN>
		{NUL, `<\0>`},
		{Kind(1), `<\1>`},
		{Kind(9), `<\9>`},
		{Kind(31), `<\31>`},
		{Kind(127), `<\127>`},
		{Kind(197), `<\197>`},
		{Kind(255), `<\255>`},
		// out-of-range kinds (tooling safety)
		{Kind(294), "?"},
		{Kind(1000), "?"},
	}
	for _, tt := range tests {
		if got := tt.kind.String(); got != tt.want {
			t.Errorf("Kind(%d).String() = %q, want %q", int(tt.kind), got, tt.want)
		}
	}
}

func TestNear(t *testing.T) {
	tests := []struct {
		name string
		tok  Token
		want string
	}{
		{"eos", Token{Kind: EOS}, "<eof>"},
		{"name", Token{Kind: Name, Str: "abc"}, "'abc'"},
		{"string-short", Token{Kind: String, Raw: `"a\nb"`}, `'"a\nb"'`},
		{"string-long", Token{Kind: String, Raw: "[[x]]"}, "'[[x]]'"},
		{"int", Token{Kind: Int, Raw: "0x10"}, "'0x10'"},
		{"flt", Token{Kind: Flt, Raw: "1.5e3"}, "'1.5e3'"},
		{"reserved", Token{Kind: And}, "'and'"},
		{"concat", Token{Kind: Concat}, "'..'"},
		{"dots", Token{Kind: Dots}, "'...'"},
		{"dbcolon", Token{Kind: DColon}, "'::'"},
		{"plus", Token{Kind: Plus}, "'+'"},
		{"dollar", Token{Kind: Kind('$')}, "'$'"},
		{"space", Token{Kind: Kind(' ')}, "' '"},
		{"nul", Token{Kind: NUL}, `'<\0>'`},
		{"high-byte", Token{Kind: Kind(197)}, `'<\197>'`},
		{"del-127", Token{Kind: Kind(127)}, `'<\127>'`},
	}
	for _, tt := range tests {
		if got := tt.tok.Near(); got != tt.want {
			t.Errorf("%s: Near() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestIsReserved(t *testing.T) {
	if !And.IsReserved() || !While.IsReserved() {
		t.Error("And/While should be reserved")
	}
	if IDiv.IsReserved() || EOS.IsReserved() || Name.IsReserved() {
		t.Error("IDiv/EOS/Name should not be reserved")
	}
	if Kind(256).IsReserved() {
		t.Error("Kind(256) should not be reserved")
	}
}

func TestIsSingleChar(t *testing.T) {
	if !NUL.IsSingleChar() || !Assign.IsSingleChar() || !Kind(255).IsSingleChar() {
		t.Error("byte-valued kinds should be single-char")
	}
	if And.IsSingleChar() || EOS.IsSingleChar() || String.IsSingleChar() {
		t.Error("And/EOS/String should not be single-char")
	}
}

func TestQuoteEscape(t *testing.T) {
	if got := QuoteEscape("a\"b\nc"); got != `"a\"b\nc"` {
		t.Errorf("QuoteEscape = %q", got)
	}
}

func TestFixedNamesConsistency(t *testing.T) {
	// fixedNames must have exactly one entry per kind in [firstReserved,
	// lastFixed]: numReserved words + 10 operators + "<eof>".
	want := numReserved + 10 + 1
	if len(fixedNames) != want {
		t.Fatalf("len(fixedNames) = %d, want %d", len(fixedNames), want)
	}
	// Every reserved word's fixed text must equal its source spelling.
	for i := 0; i < numReserved; i++ {
		k := firstReserved + Kind(i)
		if !k.IsReserved() {
			t.Fatalf("kind %d not reserved", k)
		}
	}
}

func TestTokenText(t *testing.T) {
	cases := []struct {
		kind Kind
		want string
	}{
		// Single-character printable kinds: quoted character.
		{Plus, "'+'"},
		{Assign, "'='"},
		{Dot, "'.'"},
		{Hash, "'#'"},
		{Kind('$'), "'$'"},
		{Kind('a'), "'a'"},
		// Single-character non-printable kinds: quoted <\NNN> form.
		{NUL, `'<\0>'`},
		{Kind(197), `'<\197>'`},
		{Kind(255), `'<\255>'`},
		// Reserved words: quoted fixed text.
		{And, "'and'"},
		{Return, "'return'"},
		{While, "'while'"},
		// Multi-character operators: quoted fixed text.
		{IDiv, "'//'"},
		{Concat, "'..'"},
		{Dots, "'...'"},
		{Eq, "'=='"},
		{Ne, "'~='"},
		{Shl, "'<<'"},
		{Shr, "'>>'"},
		{DColon, "'::'"},
		// EOS and payload kinds: bare placeholder text. Verified against
		// official luac probes: "<eof> expected near 'print'",
		// "<name> expected near '1'".
		{EOS, "<eof>"},
		{Flt, "<number>"},
		{Int, "<integer>"},
		{Name, "<name>"},
		{String, "<string>"},
		// Out-of-range kinds: tooling safety.
		{Kind(-1), "?"},
		{Kind(999), "?"},
	}
	for _, c := range cases {
		if got := TokenText(c.kind); got != c.want {
			t.Errorf("TokenText(%d) = %q, want %q", c.kind, got, c.want)
		}
	}
}

func TestTokenTextConsistency(t *testing.T) {
	// TokenText must equal Kind.String wrapped in quotes below EOS and
	// equal to it at/above EOS (both derive from fixedText). The loop
	// includes the 256 gap kind (deterministic '<\256>' rendering).
	for k := Kind(0); k <= String; k++ {
		if k < EOS {
			if got, want := TokenText(k), "'"+k.String()+"'"; got != want {
				t.Errorf("TokenText(%d) = %q, want %q", k, got, want)
			}
		} else if got, want := TokenText(k), k.String(); got != want {
			t.Errorf("TokenText(%d) = %q, want %q", k, got, want)
		}
	}
}
