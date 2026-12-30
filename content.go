package pdfparser

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Command represents a parsed PDF content stream command.
// PHP equivalent: structured entries returned by Page::extractRawData(),
// Page::extractDecodedRawData(), and Page::getDataCommands().
type Command struct {
	// Type is the primary operand prefix ("(", "<", "[", "/", or "").
	Type string `json:"t"`
	// Operator is the PDF operator token (e.g., "Tj", "TJ", "Tm", "Td", "Tf", "Do", "BT", "ET").
	Operator string `json:"o"`
	// Content is the string representation of the command's operands.
	Content string `json:"c"`

	// Structured operand list used internally for TJ arrays and text operators.
	operands []TextCommand
	// Optional /ActualText payload extracted from a BDC property dictionary.
	actualText     []byte
	actualTextKind string
	hasActualText  bool
}

// TextMatrix represents a positioned text fragment extracted by [Page.DataTm] or [Page.TextXY].
// PHP equivalent: entry [Tm_6, text] or [Tm_6, text, fontId, fontSize] from Page::getDataTm().
type TextMatrix struct {
	// Matrix is the 6-element PDF affine transformation matrix [a, b, c, d, x, y].
	Matrix [6]float64
	// Text is the decoded UTF-8 text string emitted at this matrix position.
	Text string
	// FontID is the active font resource identifier (populated when Config.DataTmFontInfo is true).
	FontID string
	// FontSize is the active font size string (populated when Config.DataTmFontInfo is true).
	FontSize string
	// HasFontInfo reports whether FontID and FontSize were included on this entry.
	HasFontInfo bool
}

// isBinaryContentStream applies the SPEC §3.6.1 binary stream prefix guard.
func isBinaryContentStream(stream []byte) bool {
	// Inspect bytes before the first '(' or inline image marker "ID ".
	end := len(stream)
	if idx := bytes.IndexByte(stream, '('); idx >= 0 && idx < end {
		end = idx
	}
	for i := 0; i+2 < end; i++ {
		if stream[i] == 'I' && stream[i+1] == 'D' && isWSByte(stream[i+2], DefaultPDFWhitespaces) {
			end = i
			break
		}
	}
	prefix := stream[:end]
	if !utf8.Valid(prefix) {
		return true
	}
	for _, b := range prefix {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' && b != '\f' {
			return true
		}
		if b == 0x7F {
			return true
		}
	}
	return false
}

type csTokenKind int

const (
	csTokWord csTokenKind = iota
	csTokName
	csTokString
	csTokHex
	csTokArray
	csTokDict
	csTokNumber
)

type csToken struct {
	kind     csTokenKind
	text     string
	arrItems []TextCommand
	dictHdr  *Header
}

// parseContentStreamCommands tokenizes a PDF content stream in a single linear pass,
// handling inline images (BI ... ID ... EI), balanced literal strings, hex strings,
// arrays, dictionaries, and text/graphics operators.
func parseContentStreamCommands(stream []byte, keepAll bool) []Command {
	cmds, _ := tokenize(stream, keepAll, new(workBudget))
	return cmds
}
func tokenize(stream []byte, keepAll bool, counter *workBudget) ([]Command, error) {
	counter.contentTokens = true
	if counter.limit == 0 {
		counter.limit = 1_000_000
	}
	if counter.scanLimit == 0 {
		counter.scanLimit = 256 << 20
	}
	if counter.inlineLimit == 0 {
		counter.inlineLimit = 32 << 20
	}
	if counter.formLimit == 0 {
		counter.formLimit = 100_000
	}
	if err := charge(&counter.scanned, len(stream), counter.scanLimit, LimitScanBytes); err != nil {
		return nil, err
	}
	if len(stream) == 0 || isBinaryContentStream(stream) {
		return nil, nil
	}

	var (
		commands []Command
		operands []csToken
		inText   bool
		pending  int
	)

	n := len(stream)
	pos := 0
	ws := DefaultPDFWhitespaces

scanCommands:
	for pos < n {
		pos = skipWSAndComments(stream, pos, ws)
		if pos >= n {
			break
		}

		// Hold at most one path segment's coordinates until its operator is known.
		b := stream[pos]
		numeric := b == '+' || b == '-' || b == '.' || (b >= '0' && b <= '9')
		if !keepAll && !inText && numeric && pending < 6 {
			pending++
		} else {
			if !keepAll && !inText && pending == len(operands) && pathSegment(stream[pos:], pending) {
				pending = 0
			}
			if err := charge(&counter.values, 1+pending, counter.cap(), LimitPageTokens); err != nil {
				return nil, err
			}
			pending = 0
		}
		switch {
		case b == '(':
			rawBody, next, ok := scanLiteralStringBounds(stream, pos)
			if !ok {
				pos = len(stream)
				continue
			}
			operands = append(operands, csToken{kind: csTokString, text: string(rawBody)})
			pos = next

		case b == '<' && pos+1 < n && stream[pos+1] == '<':
			hdr, next, err := parseHeaderBytes(stream, pos, nil, ws, DefaultMaxNestingDepth, counter)
			if counter.values > counter.cap() {
				return nil, &LimitError{Kind: LimitPageTokens, Limit: int64(counter.cap()), Actual: int64(counter.values)}
			}
			if err != nil {
				break scanCommands
			}
			operands = append(operands, csToken{kind: csTokDict, text: string(stream[pos:next]), dictHdr: hdr})
			pos = next

		case b == '<':
			end := bytes.IndexByte(stream[pos+1:], '>')
			if end < 0 {
				pos = n
				continue
			}
			operands = append(operands, csToken{kind: csTokHex, text: string(stream[pos+1 : pos+1+end])})
			pos = pos + 1 + end + 1

		case b == '[':
			arrTok, next := scanContentArray(stream, pos, ws, counter)
			if counter.values > counter.cap() {
				return nil, &LimitError{Kind: LimitPageTokens, Limit: int64(counter.cap()), Actual: int64(counter.values)}
			}
			operands = append(operands, arrTok)
			pos = next

		case b == '/':
			pos++
			start := pos
			for pos < n && !isWSByte(stream[pos], ws) && !isPDFDelimiter(stream[pos]) {
				pos++
			}
			operands = append(operands, csToken{kind: csTokName, text: DecodeEntities(string(stream[start:pos]))})

		case isPDFDelimiter(b):
			// Stray closing delimiter: skip safely.
			pos++

		default:
			start := pos
			for pos < n && !isWSByte(stream[pos], ws) && !isPDFDelimiter(stream[pos]) {
				pos++
			}
			word := string(stream[start:pos])

			// Check for inline image operator BI (SPEC §3.6 page.inline_images).
			if word == "BI" {
				var read int
				afterEI, ok := skipInlineImage(stream, pos, ws, &read)
				if err := charge(&counter.text, read, counter.inlineLimit, LimitInlineBytes); err != nil {
					return nil, err
				}
				if ok {
					operands = operands[:0]
					pos = afterEI
					continue
				}
			}

			if isNumericWord(word) {
				operands = append(operands, csToken{kind: csTokNumber, text: word})
				continue
			}

			// Otherwise word is a PDF operator!
			op := word
			if op == "BT" {
				inText = true
			}

			shouldKeep := keepAll || inText || isOutsideBTOperator(op)
			if shouldKeep {
				cmd := buildCommand(op, operands)
				commands = append(commands, cmd)
			}

			if op == "ET" {
				inText = false
			}
			operands = operands[:0]
		}
	}

	if err := charge(&counter.values, pending, counter.cap(), LimitPageTokens); err != nil {
		return nil, err
	}
	return commands, nil
}
func pathSegment(data []byte, n int) bool {
	end := 1
	if len(data) >= 2 && data[0] == 'r' && data[1] == 'e' {
		end = 2
	}
	if end < len(data) && !isWSByte(data[end], DefaultPDFWhitespaces) && !isPDFDelimiter(data[end]) {
		return false
	}
	switch string(data[:end]) {
	case "m", "l":
		return n == 2
	case "v", "y", "re":
		return n == 4
	case "c":
		return n == 6
	}
	return false
}

func isOutsideBTOperator(op string) bool {
	switch op {
	case "BT", "ET", "q", "Q", "cm", "Tf", "Do", "BMC", "BDC", "EMC", "MP", "DP":
		return true
	default:
		return false
	}
}

func isNumericWord(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	hasDigit := false
	hasDot := false
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			hasDigit = true
		} else if c == '.' && !hasDot {
			hasDot = true
		} else {
			return false
		}
	}
	return hasDigit
}

func scanContentArray(stream []byte, pos int, ws string, counter *workBudget) (csToken, int) {
	start := pos
	pos++ // skip '['
	n := len(stream)
	var items []TextCommand
	depth := 1

	for pos < n && depth > 0 {
		counter.values++
		if counter.values > counter.cap() {
			return csToken{}, n
		}
		pos = skipWSAndComments(stream, pos, ws)
		if pos >= n {
			break
		}
		b := stream[pos]
		switch b {
		case '[':
			depth++
			pos++
		case ']':
			depth--
			pos++
		case '(':
			rawBody, next, ok := scanLiteralStringBounds(stream, pos)
			if !ok {
				pos = len(stream)
				continue
			}
			items = append(items, TextCommand{Type: "(", Content: string(rawBody)})
			pos = next
		case '<':
			if pos+1 < n && stream[pos+1] == '<' {
				pos = skipBalancedContainer(stream, pos, ws)
				continue
			}
			end := bytes.IndexByte(stream[pos+1:], '>')
			if end < 0 {
				pos = n
				continue
			}
			items = append(items, TextCommand{Type: "<", Content: string(stream[pos+1 : pos+1+end])})
			pos = pos + 1 + end + 1
		case '/':
			pos++
			s := pos
			for pos < n && !isWSByte(stream[pos], ws) && !isPDFDelimiter(stream[pos]) {
				pos++
			}
			items = append(items, TextCommand{Type: "/", Content: string(stream[s:pos])})
		default:
			if isPDFDelimiter(b) {
				pos++
				continue
			}
			s := pos
			for pos < n && !isWSByte(stream[pos], ws) && !isPDFDelimiter(stream[pos]) {
				pos++
			}
			w := string(stream[s:pos])
			if isNumericWord(w) {
				items = append(items, TextCommand{Type: "n", Content: w})
			}
		}
	}

	return csToken{
		kind:     csTokArray,
		text:     string(stream[start:pos]),
		arrItems: items,
	}, pos
}

// skipInlineImage checks if pos (right after "BI") begins a valid inline image
// containing width (/W or /Width), height (/H or /Height), ID, image data, and EI.
func skipInlineImage(stream []byte, pos int, ws string, read *int) (end int, ok bool) {
	n := len(stream)
	p := pos
	maxDictEnd := min(n, pos+4096)
	full := stream
	stream = stream[:maxDictEnd]
	n = maxDictEnd
	defer func() {
		if *read == 0 {
			*read = max(p, end) - pos
		}
	}()
	hasW := false
	hasH := false
	foundID := false

	for p < maxDictEnd {
		p = skipWSAndComments(stream, p, ws)
		if p >= maxDictEnd {
			return pos, false
		}
		b := stream[p]
		if b == '/' {
			p++
			s := p
			for p < n && !isWSByte(stream[p], ws) && !isPDFDelimiter(stream[p]) {
				p++
			}
			name := string(stream[s:p])
			if name == "W" || name == "Width" {
				hasW = true
			} else if name == "H" || name == "Height" {
				hasH = true
			}
			continue
		}
		if b == '(' {
			if _, next, ok := scanLiteralStringBounds(stream, p); ok {
				p = next
				continue
			}
			p = n
			return pos, false
		}
		if b == '[' {
			p = skipBalancedContainer(stream, p, ws)
			continue
		}
		if b == '<' && p+1 < n && stream[p+1] == '<' {
			p = skipBalancedContainer(stream, p, ws)
			continue
		}
		if b == '<' {
			end := bytes.IndexByte(stream[p+1:], '>')
			if end < 0 {
				p = n
				return pos, false
			}
			p = p + 1 + end + 1
			continue
		}
		if isPDFDelimiter(b) {
			p++
			continue
		}
		s := p
		for p < n && !isWSByte(stream[p], ws) && !isPDFDelimiter(stream[p]) {
			p++
		}
		w := string(stream[s:p])
		if w == "ID" {
			foundID = true
			break
		}
		if w == "BT" || w == "ET" || w == "EI" {
			return pos, false
		}
	}

	if !foundID || !hasW || !hasH {
		return pos, false
	}

	stream = full
	n = len(full)
	// Skip single whitespace byte following ID (ISO 32000-1 §8.9.7).
	if p < n && (stream[p] == ' ' || stream[p] == '\n' || stream[p] == '\r' || stream[p] == '\t') {
		if stream[p] == '\r' && p+1 < n && stream[p+1] == '\n' {
			p += 2
		} else {
			p++
		}
	}

	headerBytes := p - pos
	// Scan for standalone EI token preceded by whitespace and followed by whitespace/delimiter/EOF.
	for p+2 <= n {
		idx := bytes.Index(stream[p:], []byte("EI"))
		if idx < 0 {
			return n, true
		}
		abs := p + idx
		beforeOK := abs == 0 || isWSByte(stream[abs-1], ws)
		after := abs + 2
		afterOK := after >= n || isWSByte(stream[after], ws) || isPDFDelimiter(stream[after])
		if beforeOK && afterOK {
			*read = headerBytes
			return after, true
		}
		p = abs + 2
	}
	return n, true
}

func buildCommand(op string, ops []csToken) Command {
	cmd := Command{Operator: op}
	if len(ops) == 0 {
		return cmd
	}

	first := ops[0]
	switch first.kind {
	case csTokName:
		cmd.Type = "/"
	case csTokString:
		cmd.Type = "("
	case csTokHex:
		cmd.Type = "<"
	case csTokArray:
		cmd.Type = "["
	default:
		cmd.Type = ""
	}

	// For `"` (aw ac string "), the text operand is the last token!
	if op == `"` && len(ops) >= 3 {
		last := ops[len(ops)-1]
		switch last.kind {
		case csTokString:
			cmd.Type = "("
			cmd.Content = last.text
			cmd.operands = []TextCommand{{Type: "(", Content: last.text}}
		case csTokHex:
			cmd.Type = "<"
			cmd.Content = last.text
			cmd.operands = []TextCommand{{Type: "<", Content: last.text}}
		}
		return cmd
	}

	if op == "TJ" && first.kind == csTokArray {
		cmd.Type = "["
		cmd.Content = first.text
		cmd.operands = first.arrItems
		return cmd
	}

	if (op == "Tj" || op == "'") && (first.kind == csTokString || first.kind == csTokHex) {
		cmd.Content = first.text
		cmd.operands = []TextCommand{{Type: cmd.Type, Content: first.text}}
		return cmd
	}

	if op == "BDC" {
		for _, tok := range ops {
			if tok.kind == csTokDict && tok.dictHdr != nil && tok.dictHdr.Has("ActualText") {
				at := tok.dictHdr.GetRaw("ActualText")
				switch at.Kind() {
				case ElementKindString, ElementKindHexa:
					if raw := at.RawBytes(); len(raw) > 0 {
						cmd.actualText = raw
						cmd.actualTextKind = "("
						cmd.hasActualText = true
					}
				case ElementKindArray:
					var combined []byte
					for _, el := range at.Array() {
						combined = append(combined, el.RawBytes()...)
					}
					if len(combined) > 0 {
						cmd.actualText = combined
						cmd.actualTextKind = "("
						cmd.hasActualText = true
					}
				}
			}
		}
	}

	parts := make([]string, 0, len(ops))
	for _, tok := range ops {
		parts = append(parts, tok.text)
	}
	cmd.Content = strings.Join(parts, " ")
	return cmd
}

// --- Text Extraction Engine (SPEC §3.6) ---

type matrix6 [6]float64

func identityMatrix() matrix6 {
	return matrix6{1, 0, 0, 1, 0, 0}
}

func mulMatrix(m1, m2 matrix6) matrix6 {
	return matrix6{
		m1[0]*m2[0] + m1[1]*m2[2],
		m1[0]*m2[1] + m1[1]*m2[3],
		m1[2]*m2[0] + m1[3]*m2[2],
		m1[2]*m2[1] + m1[3]*m2[3],
		m1[4]*m2[0] + m1[5]*m2[2] + m2[4],
		m1[4]*m2[1] + m1[5]*m2[3] + m2[5],
	}
}

func parseFloatOperands(s string, count int) ([]float64, bool) {
	fields := strings.Fields(s)
	if len(fields) < count {
		return nil, false
	}
	out := make([]float64, count)
	for i := range count {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

type mcKind int

const (
	mcOther mcKind = iota
	mcActualText
	mcReversedChars
)

type mcEntry struct {
	kind             mcKind
	actualText       []byte
	hasPos           bool
	posX             float64
	posY             float64
	factorX, factorY float64
}

func containsControlChars(s string) bool {
	for _, r := range s {
		if (r >= 0x00 && r <= 0x08) || (r >= 0x0E && r <= 0x1F) || r == 0x7F {
			return true
		}
	}
	return false
}

func reverseRunes(s string) string {
	body := strings.TrimLeft(s, " \t\n")
	prefix := s[:len(s)-len(body)]
	runes := []rune(body)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return prefix + string(runes)
}

func stripCRAndLF(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for i := range len(s) {
		if s[i] != '\r' && s[i] != '\n' {
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

// extractTextFromStream extracts plain text (with trailing " ") or text array fragments.
func extractTextFromStream(stream []byte, resourceObj *Object, page *Page, withWhitespace bool, visited map[string]struct{}, depth int, x *extraction) string {
	parts := extractTextPartsFromStream(stream, resourceObj, page, withWhitespace, visited, depth, x)
	if !withWhitespace {
		return strings.Join(parts, "")
	}
	return strings.Join(parts, "") + " "
}

func extractTextPartsFromStream(stream []byte, resourceObj *Object, page *Page, withWhitespace bool, visited map[string]struct{}, depth int, x *extraction) []string {
	return extractCommands(x.commands(stream), resourceObj, page, withWhitespace, visited, depth, nil, x)
}
func extractCommands(commands []Command, resourceObj *Object, page *Page, withWhitespace bool, visited map[string]struct{}, depth int, positions map[int]string, x *extraction) []string {
	if len(commands) == 0 {
		return nil
	}

	// Build local resource lookups (Form XObject's own resources take precedence over page).
	var fonts map[string]*Font
	var fontOrder []*Font
	var xobjects map[string]*Object

	if resourceObj != nil && resourceObj.kind == ObjectKindForm {
		fonts, fontOrder = collectFontsFromHeader(resourceObj.header, resourceObj.doc)
		xobjects = collectXObjectsFromHeader(resourceObj.header, resourceObj.doc)
	}
	if len(fonts) == 0 && page != nil {
		fonts, fontOrder = page.fontsWithOrder()
	}
	if len(xobjects) == 0 && page != nil {
		xobjects = collectXObjectsFromHeader(page.header, page.doc)
	}

	var doc *Document
	if resourceObj != nil {
		doc = resourceObj.doc
	}
	if doc == nil && page != nil {
		doc = page.doc
	}

	// Select default font (SPEC §3.6.3).
	var currentFont *Font
	if len(fontOrder) > 0 {
		currentFont = fontOrder[0]
	} else if doc != nil {
		currentFont = doc.FirstFont()
	}
	if currentFont == nil {
		currentFont = &Font{Object: &Object{doc: doc}, fromBytes: 1}
	}
	currentFontSize := 1.0

	cm := identityMatrix()
	type graphicsState struct {
		matrix matrix6
		font   *Font
		size   float64
	}
	var cmStack []graphicsState
	tm := identityMatrix()
	tdX, tdY := 0.0, 0.0
	tl := 0.0

	hasPrevPos := false
	prevX, prevY := 0.0, 0.0

	var outParts []string
	var revBuf []string
	var mcStack []mcEntry

	var actual []int
	reversed := 0
	inActualText := func() *mcEntry {
		if len(actual) == 0 {
			return nil
		}
		return &mcStack[actual[len(actual)-1]]
	}
	inReversed := func() bool { return reversed > 0 }
	emitFragment := func(frag string, curX, curY, factorX, factorY float64) {
		frag = stripCRAndLF(frag)
		if !withWhitespace {
			if inReversed() {
				revBuf = append(revBuf, frag)
			} else {
				outParts = append(outParts, frag)
			}
			return
		}

		wsPrefix := ""
		reversed := inReversed()
		if hasPrevPos {
			if math.Abs(curY-prevY) >= math.Abs(factorY)/4.0 && (factorY != 0 || curY != prevY) {
				wsPrefix = "\n"
			} else {
				dx := curX - prevX
				if reversed {
					dx = prevX - curX
				}
				if dx >= math.Abs(factorX*7.0) && math.Abs(factorX) > 0 {
					wsPrefix = "\t"
				} else if dx >= math.Abs(factorX*2.0) && math.Abs(factorX) > 0 {
					wsPrefix = " "
				}
			}
		}

		target := &outParts
		if reversed {
			target = &revBuf
		}

		var piece string
		if reversed && wsPrefix != "\n" {
			piece = frag + wsPrefix
		} else {
			if wsPrefix == " " && len(*target) > 0 && strings.HasSuffix((*target)[len(*target)-1], " ") {
				(*target)[len(*target)-1] = strings.TrimSuffix((*target)[len(*target)-1], " ")
			}
			piece = wsPrefix + frag
			// Collapse leading double spaces/tabs (SPEC §3.6.4).
			if len(piece) >= 2 && (piece[0] == ' ' || piece[0] == '\t') && (piece[1] == ' ' || piece[1] == '\t') {
				piece = " " + piece[2:]
			}
		}

		*target = append(*target, piece)

		runeLen := float64(utf8.RuneCountInString(frag))
		prevX = curX - runeLen*(factorX/2.0)
		prevY = curY
		hasPrevPos = true
	}

	decodeWithFallback := func(ops []TextCommand, factorX float64) string {
		decoded := currentFont.decodeText(ops, math.Abs(factorX), x)
		if containsControlChars(decoded) && len(fontOrder) > 1 {
			for _, alt := range fontOrder[:min(16, len(fontOrder))] {
				if alt == nil || alt == currentFont {
					continue
				}
				if err := charge(&x.tokens.values, 1, x.tokens.cap(), LimitPageTokens); err != nil {
					x.failure = err
					return ""
				}
				try := alt.decodeText(ops, math.Abs(factorX), x)
				if !containsControlChars(try) {
					return try
				}
			}
		}
		return decoded
	}

	for ci, cmd := range commands {
		if x.failure != nil {
			return nil
		}
		switch cmd.Operator {
		case "q":
			cmStack = append(cmStack, graphicsState{cm, currentFont, currentFontSize})

		case "Q":
			if len(cmStack) > 0 {
				saved := cmStack[len(cmStack)-1]
				cm, currentFont, currentFontSize = saved.matrix, saved.font, saved.size
				cmStack = cmStack[:len(cmStack)-1]
			}

		case "cm":
			if vals, ok := parseFloatOperands(cmd.Content, 6); ok {
				opM := matrix6{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]}
				cm = opM
			}

		case "BT":
			tm = identityMatrix()
			tdX, tdY = 0, 0
			tl = 0

		case "ET":
			// End of text block.

		case "Tf":
			fields := strings.Fields(cmd.Content)
			if len(fields) >= 2 {
				fontKey := fields[0]
				if f := lookupFont(fonts, fontKey); f != nil {
					currentFont = f
					if sz, err := strconv.ParseFloat(fields[1], 64); err == nil && !math.IsNaN(sz) && !math.IsInf(sz, 0) {
						currentFontSize = sz
					}
				}
			}

		case "Tm":
			if vals, ok := parseFloatOperands(cmd.Content, 6); ok {
				// PHP keeps the accumulated Td offset until the next BT.
				tm = matrix6{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]}
			}

		case "Td":
			if vals, ok := parseFloatOperands(cmd.Content, 2); ok {
				tdX += vals[0] * (tm[0] + tm[2])
				tdY += vals[1] * (tm[1] + tm[3])
			}

		case "TD":
			if vals, ok := parseFloatOperands(cmd.Content, 2); ok {
				tl = -vals[1] * (tm[1] + tm[3])
				tdX += vals[0] * (tm[0] + tm[2])
				tdY += vals[1] * (tm[1] + tm[3])
			}

		case "TL":
			if vals, ok := parseFloatOperands(cmd.Content, 1); ok {
				tl = vals[0] * (tm[1] + tm[3])
			}

		case "T*":
			tdY -= tl

		case "Tj", "TJ", "'", `"`:
			if cmd.Operator == "'" || cmd.Operator == `"` {
				tdY -= tl
			}
			curX := cm[4] + tm[4] + tdX
			curY := cm[5] + tm[5] + tdY
			factorX := -currentFontSize * (tm[0] + tm[2])
			factorY := currentFontSize * (tm[1] + tm[3])

			if at := inActualText(); at != nil {
				if !at.hasPos {
					if positions != nil {
						positions[ci] = currentFont.decodeActualText(at.actualText, x)
					}
					at.hasPos = true
					at.posX = curX
					at.posY = curY
					at.factorX, at.factorY = factorX, factorY
				}
				continue
			}

			frag := decodeWithFallback(cmd.operands, factorX)
			if positions != nil {
				positions[ci] = stripCRAndLF(frag)
			}
			emitFragment(frag, curX, curY, factorX, factorY)

		case "BDC":
			if cmd.hasActualText {
				actual = append(actual, len(mcStack))
				mcStack = append(mcStack, mcEntry{
					kind:       mcActualText,
					actualText: cmd.actualText,
				})
			} else {
				mcStack = append(mcStack, mcEntry{kind: mcOther})
			}

		case "BMC":
			tag := strings.TrimSpace(cmd.Content)
			if tag == "ReversedChars" {
				for _, frag := range revBuf {
					outParts = append(outParts, reverseRunes(frag))
				}
				revBuf = revBuf[:0]
				reversed++
				mcStack = append(mcStack, mcEntry{kind: mcReversedChars})
			} else {
				mcStack = append(mcStack, mcEntry{kind: mcOther})
			}

		case "EMC":
			if len(mcStack) == 0 {
				continue
			}
			top := mcStack[len(mcStack)-1]
			mcStack = mcStack[:len(mcStack)-1]

			switch top.kind {
			case mcActualText:
				actual = actual[:len(actual)-1]
				if len(top.actualText) > 0 {
					curX := cm[4] + tm[4] + tdX
					curY := cm[5] + tm[5] + tdY
					if top.hasPos {
						curX, curY = top.posX, top.posY
					}
					factorX := -currentFontSize * (tm[0] + tm[2])
					factorY := currentFontSize * (tm[1] + tm[3])
					if top.hasPos {
						factorX, factorY = top.factorX, top.factorY
					}
					decoded := currentFont.decodeActualText(top.actualText, x)
					emitFragment(decoded, curX, curY, factorX, factorY)
				}
			case mcReversedChars:
				reversed--
				for _, frag := range revBuf {
					outParts = append(outParts, reverseRunes(frag))
				}
				revBuf = revBuf[:0]
			}

		case "Do":
			if positions != nil {
				continue
			}
			name := strings.TrimSpace(cmd.Content)
			xobj := lookupXObject(xobjects, name)
			if xobj == nil && page != nil && resourceObj != page.Object && len(xobjects) != 0 {
				xobj = lookupXObject(collectXObjectsFromHeader(page.header, page.doc), name)
			}
			limit := DefaultMaxIndirectionDepth
			if page != nil && page.doc != nil && page.doc.cfg.MaxIndirectionDepth > 0 {
				limit = min(limit, page.doc.cfg.MaxIndirectionDepth)
			}
			if depth >= limit || xobj == nil || xobj.kind != ObjectKindForm {
				continue
			}
			if xobj.id != "" {
				if _, seen := visited[xobj.id]; seen {
					continue
				}
				visited[xobj.id] = struct{}{}
			}
			if err := charge(&x.tokens.forms, 1, x.tokens.formLimit, LimitForms); err != nil {
				x.failure = err
				return nil
			}
			if withWhitespace {
				xText := extractTextFromStream(xobj.content, xobj, page, true, visited, depth+1, x)
				if xText != " " && xText != "" {
					if inReversed() {
						revBuf = append(revBuf, strings.TrimRight(xText, " "))
					} else {
						outParts = append(outParts, strings.TrimRight(xText, " "))
					}
				}
			} else {
				xParts := extractTextPartsFromStream(xobj.content, xobj, page, false, visited, depth+1, x)
				if inReversed() {
					revBuf = append(revBuf, xParts...)
				} else {
					outParts = append(outParts, xParts...)
				}
			}
		}
	}

	// Flush any unclosed reversed buffer cleanly.
	for _, frag := range revBuf {
		outParts = append(outParts, reverseRunes(frag))
	}

	return outParts
}

func cleanResourceKey(key string) string {
	var sb strings.Builder
	for i := range len(key) {
		b := key[i]
		if (b >= '0' && b <= '9') || b == '.' || b == '_' || b == '-' {
			sb.WriteByte(b)
		}
	}
	return sb.String()
}

func lookupFont(fonts map[string]*Font, id string) *Font {
	if len(fonts) == 0 {
		return nil
	}
	if f, ok := fonts[id]; ok {
		return f
	}
	if cleaned := cleanResourceKey(id); cleaned != "" {
		if f, ok := fonts[cleaned]; ok {
			return f
		}
	}
	return nil
}

func lookupXObject(xobjects map[string]*Object, id string) *Object {
	if len(xobjects) == 0 {
		return nil
	}
	if obj, ok := xobjects[id]; ok {
		return obj
	}
	if cleaned := cleanResourceKey(id); cleaned != "" {
		if obj, ok := xobjects[cleaned]; ok {
			return obj
		}
	}
	return nil
}
