package palette

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// EvalMath evaluates a simple arithmetic expression (e.g. "(12 + 34) * 2.5", "sqrt(144)", "0xff + 1").
// It returns (formattedResult, ok). Plain single numbers without operators return ok=false unless hex/bin.
func EvalMath(input string) (string, bool) {
	s := strings.TrimSpace(input)
	if s == "" || len(s) > 120 {
		return "", false
	}
	// Strip optional leading '='
	explicit := false
	if strings.HasPrefix(s, "=") {
		explicit = true
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return "", false
	}

	p := &exprParser{src: s}
	val, err := p.parseExpr()
	if err != nil || p.pos < len(p.src) || math.IsNaN(val) || math.IsInf(val, 0) {
		return "", false
	}
	// Require at least one operator, function, or hex/binary literal unless leading '=' was used
	if !explicit && !p.hasOp && !p.hasSpecial {
		return "", false
	}

	if math.Abs(val-math.Round(val)) < 1e-10 && math.Abs(val) < 1e15 {
		return strconv.FormatInt(int64(math.Round(val)), 10), true
	}
	return strconv.FormatFloat(val, 'f', -1, 64), true
}

type exprParser struct {
	src        string
	pos        int
	hasOp      bool
	hasSpecial bool
}

func (p *exprParser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *exprParser) peek() byte {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *exprParser) parseExpr() (float64, error) {
	left, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		ch := p.peek()
		if ch != '+' && ch != '-' {
			break
		}
		p.pos++
		p.hasOp = true
		right, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if ch == '+' {
			left += right
		} else {
			left -= right
		}
	}
	return left, nil
}

func (p *exprParser) parseTerm() (float64, error) {
	left, err := p.parsePower()
	if err != nil {
		return 0, err
	}
	for {
		ch := p.peek()
		if ch != '*' && ch != '/' && ch != '%' {
			break
		}
		p.pos++
		p.hasOp = true
		right, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		switch ch {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, errors.New("divide by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, errors.New("mod by zero")
			}
			left = math.Mod(left, right)
		}
	}
	return left, nil
}

func (p *exprParser) parsePower() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	if p.peek() == '^' {
		p.pos++
		p.hasOp = true
		exp, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *exprParser) parseUnary() (float64, error) {
	ch := p.peek()
	if ch == '+' {
		p.pos++
		return p.parseUnary()
	}
	if ch == '-' {
		p.pos++
		p.hasOp = true
		v, err := p.parseUnary()
		return -v, err
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (float64, error) {
	ch := p.peek()
	if ch == '(' {
		p.pos++
		p.hasOp = true
		v, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		if p.peek() != ')' {
			return 0, errors.New("missing )")
		}
		p.pos++
		return p.parsePostfix(v), nil
	}

	// Identifier (functions & constants)
	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
		start := p.pos
		for p.pos < len(p.src) && ((p.src[p.pos] >= 'a' && p.src[p.pos] <= 'z') || (p.src[p.pos] >= 'A' && p.src[p.pos] <= 'Z') || (p.src[p.pos] >= '0' && p.src[p.pos] <= '9')) {
			p.pos++
		}
		name := strings.ToLower(p.src[start:p.pos])
		switch name {
		case "pi":
			p.hasSpecial = true
			return math.Pi, nil
		case "e":
			p.hasSpecial = true
			return math.E, nil
		}
		if p.peek() != '(' {
			return 0, fmt.Errorf("unknown identifier %q", name)
		}
		p.pos++
		p.hasSpecial = true
		arg, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		if p.peek() != ')' {
			return 0, errors.New("missing )")
		}
		p.pos++
		var res float64
		switch name {
		case "sqrt":
			res = math.Sqrt(arg)
		case "abs":
			res = math.Abs(arg)
		case "round":
			res = math.Round(arg)
		case "floor":
			res = math.Floor(arg)
		case "ceil":
			res = math.Ceil(arg)
		case "sin":
			res = math.Sin(arg)
		case "cos":
			res = math.Cos(arg)
		case "tan":
			res = math.Tan(arg)
		case "log":
			res = math.Log10(arg)
		case "ln":
			res = math.Log(arg)
		default:
			return 0, fmt.Errorf("unknown function %q", name)
		}
		return p.parsePostfix(res), nil
	}

	// Hex (0x...) or Binary (0b...)
	if ch == '0' && p.pos+1 < len(p.src) && (p.src[p.pos+1] == 'x' || p.src[p.pos+1] == 'X' || p.src[p.pos+1] == 'b' || p.src[p.pos+1] == 'B') {
		base := 16
		if p.src[p.pos+1] == 'b' || p.src[p.pos+1] == 'B' {
			base = 2
		}
		p.pos += 2
		start := p.pos
		for p.pos < len(p.src) && isDigitInBase(p.src[p.pos], base) {
			p.pos++
		}
		if p.pos == start {
			return 0, errors.New("invalid literal")
		}
		n, err := strconv.ParseInt(p.src[start:p.pos], base, 64)
		if err != nil {
			return 0, err
		}
		p.hasSpecial = true
		return p.parsePostfix(float64(n)), nil
	}

	// Decimal number
	start := p.pos
	dotSeen := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c >= '0' && c <= '9' {
			p.pos++
		} else if c == '.' && !dotSeen {
			dotSeen = true
			p.pos++
		} else {
			break
		}
	}
	if p.pos == start {
		return 0, errors.New("expected number")
	}
	val, err := strconv.ParseFloat(p.src[start:p.pos], 64)
	if err != nil {
		return 0, err
	}
	return p.parsePostfix(val), nil
}

func (p *exprParser) parsePostfix(v float64) float64 {
	// Support trailing '%' as percentage when not followed by a digit (so "50%" = 0.5, while "10 % 3" stays modulo)
	if p.pos < len(p.src) && p.src[p.pos] == '%' {
		nextPos := p.pos + 1
		for nextPos < len(p.src) && unicode.IsSpace(rune(p.src[nextPos])) {
			nextPos++
		}
		if nextPos >= len(p.src) || !((p.src[nextPos] >= '0' && p.src[nextPos] <= '9') || p.src[nextPos] == '(') {
			p.pos++
			p.hasOp = true
			return v / 100
		}
	}
	return v
}

func isDigitInBase(c byte, base int) bool {
	if base == 2 {
		return c == '0' || c == '1'
	}
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
