package pdfparser_test

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"unicode/utf8"

	pdfparser "github.com/bowerbird-si/laravel-go-pdf-parser"
)

type conformanceGroup struct {
	Group string            `json:"group"`
	Cases []conformanceCase `json:"cases"`
}

type conformanceCase struct {
	ID       string              `json:"id"`
	Ability  string              `json:"ability"`
	Op       string              `json:"op"`
	Input    json.RawMessage     `json:"input"`
	Expected conformanceExpected `json:"expected"`
	Notes    string              `json:"notes"`
}

type conformanceExpected struct {
	Status    string `json:"status"`
	Value     any    `json:"value"`
	Exception string `json:"exception"`
	Message   string `json:"message"`
}

func TestConformanceSuite(t *testing.T) {
	baseDir := filepath.Join("testdata", "conformance")
	pdfsDir := filepath.Join(baseDir, "pdfs")

	manifestRaw, err := os.ReadFile(filepath.Join(baseDir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest struct {
		Files      map[string]int `json:"files"`
		TotalCases int            `json:"total_cases"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}

	groupFiles := make([]string, 0, len(manifest.Files))
	for name := range manifest.Files {
		groupFiles = append(groupFiles, name)
	}
	sort.Strings(groupFiles)

	totalRun := 0
	for _, fname := range groupFiles {
		raw, err := os.ReadFile(filepath.Join(baseDir, fname))
		if err != nil {
			t.Fatalf("read group %s: %v", fname, err)
		}
		var grp conformanceGroup
		if err := json.Unmarshal(raw, &grp); err != nil {
			t.Fatalf("unmarshal group %s: %v", fname, err)
		}

		t.Run(grp.Group, func(t *testing.T) {
			for _, tc := range grp.Cases {
				totalRun++
				t.Run(tc.ID, func(t *testing.T) {
					runConformanceCase(t, tc, pdfsDir)
				})
			}
		})
	}

	if totalRun != manifest.TotalCases {
		t.Fatalf("ran %d cases, manifest declared %d", totalRun, manifest.TotalCases)
	}
}

func parseInputMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	if len(raw) == 0 || string(raw) == "[]" || string(raw) == "null" {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal input %s: %v", string(raw), err)
	}
	return m
}

func buildParserFromInput(t *testing.T, input map[string]any) *pdfparser.Parser {
	t.Helper()
	var opts []pdfparser.Option

	if cfgMap, ok := input["cfg"].(map[string]any); ok {
		if v, ok := cfgMap["ignore_filter_decoding_errors"].(bool); ok {
			opts = append(opts, pdfparser.WithIgnoreFilterDecodingErrors(v))
		}
		if v, ok := cfgMap["ignore_missing_filter_decoders"].(bool); ok {
			opts = append(opts, pdfparser.WithIgnoreMissingFilterDecoders(v))
		}
	}
	if confMap, ok := input["config"].(map[string]any); ok {
		if v, ok := confMap["font_space_limit"].(float64); ok {
			opts = append(opts, pdfparser.WithFontSpaceLimit(int(v)))
		}
		if v, ok := confMap["horizontal_offset"].(string); ok {
			opts = append(opts, pdfparser.WithHorizontalOffset(v))
		}
		if v, ok := confMap["pdf_whitespaces"].(string); ok {
			opts = append(opts, pdfparser.WithPDFWhitespaces(v))
		}
		if v, ok := confMap["pdf_whitespaces_regex"].(string); ok {
			opts = append(opts, pdfparser.WithPDFWhitespacesRegex(v))
		}
		if v, ok := confMap["retain_image_content"].(bool); ok {
			opts = append(opts, pdfparser.WithRetainImageContent(v))
		}
		if v, ok := confMap["decode_memory_limit"].(float64); ok {
			opts = append(opts, pdfparser.WithDecodeMemoryLimit(int64(v)))
		}
		if v, ok := confMap["max_nesting_depth"].(float64); ok {
			opts = append(opts, pdfparser.WithMaxNestingDepth(int(v)))
		}
		if v, ok := confMap["data_tm_font_info"].(bool); ok {
			opts = append(opts, pdfparser.WithDataTmFontInfo(v))
		}
		if v, ok := confMap["ignore_encryption"].(bool); ok {
			opts = append(opts, pdfparser.WithIgnoreEncryption(v))
		}
	}

	p, err := pdfparser.New(opts...)
	if err != nil {
		t.Fatalf("pdfparser.New: %v", err)
	}
	return p
}

func parseDocFromInput(t *testing.T, input map[string]any, pdfsDir string) (*pdfparser.Document, error) {
	t.Helper()
	p := buildParserFromInput(t, input)
	if name, ok := input["pdf"].(string); ok {
		raw, err := os.ReadFile(filepath.Join(pdfsDir, name))
		if err != nil {
			t.Fatalf("read synthetic pdf %s: %v", name, err)
		}
		return p.ParseBytes(raw)
	}
	if b64, ok := input["raw_base64"].(string); ok {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			t.Fatalf("decode raw_base64: %v", err)
		}
		return p.ParseBytes(raw)
	}
	rawStr, _ := input["raw"].(string)
	return p.ParseBytes([]byte(rawStr))
}

func runConformanceCase(t *testing.T, tc conformanceCase, pdfsDir string) {
	input := parseInputMap(t, tc.Input)

	// Intentional documented divergences per ADR 0002 & SPEC §4.3.5:
	switch tc.ID {
	case "config-all-defaults":
		// ADR 0002 §1: DecodeMemoryLimit defaults to 32 MiB (33,554,432) instead of PHP's 0 (unlimited).
		c := pdfparser.DefaultConfig()
		if c.FontSpaceLimit != -50 || c.HorizontalOffset != " " ||
			hex.EncodeToString([]byte(c.PDFWhitespaces)) != "00090a0c0d20" ||
			c.PDFWhitespacesRegex != `[\0\t\n\f\r ]` ||
			!c.RetainImageContent ||
			c.DecodeMemoryLimit != pdfparser.DefaultDecodeMemoryLimit ||
			c.MaxNestingDepth != 5000 ||
			c.DataTmFontInfo || c.IgnoreEncryption {
			t.Fatalf("unexpected DefaultConfig: %+v", c)
		}
		return

	case "filter-asciihex-odd-with-eod":
		// ADR 0002 §6: ISO 32000-1 §7.4.2 pads trailing '0' -> 0x41 0x40 (PHP emits 0x41 0x04).
		got, err := pdfparser.DecodeFilter("ASCIIHexDecode", []byte("414>"), 0)
		if err != nil || !bytes.Equal(got, []byte{0x41, 0x40}) {
			t.Fatalf("ISO 32000-1 ASCIIHex odd EOD: got %x, err %v", got, err)
		}
		return

	case "filter-ascii85-z-shortcut":
		// ADR 0002 §6: ISO 32000-1 §7.4.3 defines standalone 'z' as 4 zero bytes (PHP errors).
		got, err := pdfparser.DecodeFilter("ASCII85Decode", []byte("z~>"), 0)
		if err != nil || !bytes.Equal(got, []byte{0, 0, 0, 0}) {
			t.Fatalf("ISO 32000-1 ASCII85 'z' shortcut: got %x, err %v", got, err)
		}
		return

	case "element-string-escapes":
		// SPEC §4.3.5 & ISO 32000-1 §7.3.4.2 single-pass literal unescaping preserves '\\' before space.
		off := 0
		el, ok := pdfparser.ParseElementString(input["raw"].(string), nil, &off)
		if !ok || off != 29 || el.String() != `Hello (world) A \ end` {
			t.Fatalf("single-pass ElementString: ok=%v off=%d got=%q", ok, off, el.String())
		}
		return

	case "page-text-escaped-strings":
		// SPEC §4.3.5 & ISO 32000-1 §7.3.4.2 single-pass literal unescaping preserves '\\' before space.
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		pages, err := doc.Pages()
		if err != nil {
			t.Fatalf("pages: %v", err)
		}
		want := "Nested (parens) and (escaped) \\ slash\nOctal ABC\nHello\nUTF\u20ac "
		if got, err := pages[0].Text(); err != nil || got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		return
	}

	gotVal, gotErr := dispatchConformanceOp(t, tc.Op, input, pdfsDir)

	if tc.Expected.Status == "error" {
		if gotErr == nil {
			t.Fatalf("expected error (%s: %s), got ok value: %#v", tc.Expected.Exception, tc.Expected.Message, gotVal)
		}
		assertExpectedErrorKind(t, tc, gotErr)
		return
	}

	if gotErr != nil {
		t.Fatalf("expected ok, got error: %v", gotErr)
	}

	assertJSONEquivalent(t, tc.Op, gotVal, tc.Expected.Value)
}

func assertExpectedErrorKind(t *testing.T, tc conformanceCase, err error) {
	t.Helper()
	switch tc.Expected.Exception {
	case "EmptyPdfException":
		if !errors.Is(err, pdfparser.ErrEmptyPDF) {
			t.Fatalf("expected ErrEmptyPDF, got %v", err)
		}
	case "MissingPdfHeaderException":
		if !errors.Is(err, pdfparser.ErrMissingPDFHeader) {
			t.Fatalf("expected ErrMissingPDFHeader, got %v", err)
		}
	case "MissingCatalogException":
		if !errors.Is(err, pdfparser.ErrMissingCatalog) {
			t.Fatalf("expected ErrMissingCatalog, got %v", err)
		}
	case "NotImplementedException":
		if !errors.Is(err, pdfparser.ErrUnsupportedFilter) {
			t.Fatalf("expected ErrUnsupportedFilter, got %v", err)
		}
	case "EncodingNotFoundException":
		if !errors.Is(err, pdfparser.ErrEncodingNotFound) {
			t.Fatalf("expected ErrEncodingNotFound, got %v", err)
		}
	}
}

func dispatchConformanceOp(t *testing.T, op string, input map[string]any, pdfsDir string) (any, error) {
	t.Helper()
	switch op {
	case "parser.parse_file_text":
		p := buildParserFromInput(t, input)
		doc, err := p.ParseFile(filepath.Join(pdfsDir, input["pdf"].(string)))
		if err != nil {
			return nil, err
		}
		return doc.Text()

	case "parser.parse_content_summary":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		ids := doc.ObjectIDs()
		sort.Strings(ids)
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		txt, err := doc.Text()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"object_count": len(ids),
			"object_ids":   ids,
			"page_count":   len(pages),
			"text":         txt,
		}, nil

	case "parser.parse_content_only":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		ids := doc.ObjectIDs()
		sort.Strings(ids)
		return map[string]any{
			"object_count": len(ids),
			"object_ids":   ids,
		}, nil

	case "document.get_text":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		if lim, ok := input["page_limit"].(float64); ok {
			return doc.Text(int(lim))
		}
		return doc.Text()

	case "document.get_pages_summary":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(pages))
		for _, pg := range pages {
			fkeys := make([]any, 0)
			for _, k := range pg.FontKeys() {
				if iv, err := strconv.Atoi(k); err == nil {
					fkeys = append(fkeys, iv)
				} else {
					fkeys = append(fkeys, k)
				}
			}
			text, err := pg.Text()
			if err != nil {
				return nil, err
			}
			parts, err := pg.TextArray()
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"page_number": pg.PageNumber(),
				"text":        text,
				"text_array":  parts,
				"font_keys":   fkeys,
			})
		}
		return out, nil

	case "document.get_details":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		return doc.Details(), nil

	case "document.xmp_direct":
		doc, err := pdfparser.NewDocument()
		if err != nil {
			return nil, err
		}
		if pkts, ok := input["packets"].([]any); ok {
			for _, p := range pkts {
				doc.ExtractXMPMetadata(p.(string))
			}
		}
		doc.Init()
		return doc.Details(), nil

	case "document.get_objects_by_type":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		typ := input["type"].(string)
		sub, _ := input["subtype"].(string)
		var objs map[string]*pdfparser.Object
		var has bool
		if sub != "" {
			objs = doc.ObjectsByType(typ, sub)
			has = doc.HasObjectsByType(typ, sub)
		} else {
			objs = doc.ObjectsByType(typ)
			has = doc.HasObjectsByType(typ)
		}
		ids := make([]string, 0, len(objs))
		for id := range objs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return map[string]any{"has": has, "ids": ids}, nil

	case "document.get_object_by_id":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		obj := doc.ObjectByID(input["id"].(string))
		if obj == nil {
			return map[string]any{"found": false}, nil
		}
		var contentLen any
		var contentHex any
		if obj.HasContent() {
			c := obj.Content()
			contentLen = len(c)
			contentHex = hex.EncodeToString(c)
		} else if obj.Kind() == pdfparser.ObjectKindImage {
			contentLen = nil
			contentHex = nil
		} else {
			contentLen = 0
			contentHex = ""
		}
		return map[string]any{
			"found":       true,
			"class":       obj.ClassName(),
			"details":     obj.Details(false),
			"content_len": contentLen,
			"content_hex": contentHex,
		}, nil

	case "document.get_dictionary_keys":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		dict := doc.Dictionary()
		out := make(map[string]any, len(dict))
		for typ, entry := range dict {
			allIDs := make([]string, 0, len(entry.All))
			for id := range entry.All {
				allIDs = append(allIDs, id)
			}
			sort.Strings(allIDs)
			var subOut any
			if len(entry.Subtype) == 0 {
				subOut = []any{}
			} else {
				m := make(map[string]any, len(entry.Subtype))
				for st, stObjs := range entry.Subtype {
					stIDs := make([]string, 0, len(stObjs))
					for id := range stObjs {
						stIDs = append(stIDs, id)
					}
					sort.Strings(stIDs)
					m[st] = stIDs
				}
				subOut = m
			}
			out[typ] = map[string]any{"all": allIDs, "subtype": subOut}
		}
		return out, nil

	case "document.get_fonts_summary":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		fonts := doc.Fonts()
		var firstName any
		if f := doc.FirstFont(); f != nil {
			firstName = f.Name()
		}
		if len(fonts) == 0 {
			return map[string]any{"first_font_name": firstName, "fonts": []any{}}, nil
		}
		fontsOut := make(map[string]any, len(fonts))
		for id, f := range fonts {
			fontsOut[id] = map[string]any{
				"name":    f.Name(),
				"type":    f.Type(),
				"details": f.Details(false),
			}
		}
		return map[string]any{"first_font_name": firstName, "fonts": fontsOut}, nil

	case "document.get_trailer":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		return doc.Trailer().Details(false), nil

	case "page.get_text":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		return pages[idx].Text()

	case "page.get_text_array":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		return pages[idx].TextArray()

	case "page.get_details":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		deep := true
		if b, ok := input["deep"].(bool); ok {
			deep = b
		}
		return pages[idx].Details(deep), nil

	case "page.get_xobjects":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		pg := pages[idx]
		xobjs := pg.XObjects()
		out := make(map[string]any, len(xobjs))
		for k, obj := range xobjs {
			var clen any
			if obj.HasContent() {
				clen = len(obj.Content())
			}
			text, err := obj.Text(pg)
			if err != nil {
				return nil, err
			}
			out[k] = map[string]any{
				"class":       obj.ClassName(),
				"content_len": clen,
				"text":        text,
			}
		}
		return out, nil

	case "page.get_data_tm":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		tms, err := pages[idx].DataTm()
		if err != nil {
			return nil, err
		}
		return encodeTextMatrices(tms), nil

	case "page.get_text_xy":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		var xPtr, yPtr *float64
		if v, ok := input["x"].(float64); ok {
			xPtr = &v
		}
		if v, ok := input["y"].(float64); ok {
			yPtr = &v
		}
		xe := floatOrZero(input["x_error"])
		ye := floatOrZero(input["y_error"])
		matches, err := pages[idx].TextXY(xPtr, yPtr, xe, ye)
		if err != nil {
			return nil, err
		}
		return encodeTextMatrices(matches), nil

	case "page.get_data_commands":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		pages, err := doc.Pages()
		if err != nil {
			return nil, err
		}
		idx := int(floatOrZero(input["page_index"]))
		cmds, err := pages[idx].DataCommands()
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(cmds))
		for _, c := range cmds {
			out = append(out, map[string]any{"t": c.Type, "o": c.Operator, "c": c.Content})
		}
		return out, nil

	case "font.calculate_text_width":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		font := doc.FirstFont()
		if font == nil {
			return nil, errors.New("no font")
		}
		w, missing := font.CalculateTextWidth(input["text"].(string))
		var wVal any
		if w != nil {
			wVal = *w
		}
		return map[string]any{"width": wVal, "missing": missing}, nil

	case "font.translate_char":
		doc, err := parseDocFromInput(t, input, pdfsDir)
		if err != nil {
			return nil, err
		}
		font := doc.FirstFont()
		if font == nil {
			return nil, errors.New("no font")
		}
		raw, err := hex.DecodeString(input["hex"].(string))
		if err != nil {
			return nil, err
		}
		useDefault := true
		if b, ok := input["use_default"].(bool); ok {
			useDefault = b
		}
		return font.TranslateChar(raw, useDefault), nil

	case "font.static_helper":
		fn := input["fn"].(string)
		switch fn {
		case "decodeOctal":
			return pdfparser.DecodeOctal(input["arg"].(string)), nil
		case "decodeHexadecimal":
			addBraces, _ := input["add_braces"].(bool)
			return pdfparser.DecodeHexadecimal(input["arg"].(string), addBraces), nil
		case "decodeEntities":
			return pdfparser.DecodeEntities(input["arg"].(string)), nil
		case "decodeUnicode":
			b, err := hex.DecodeString(input["hex"].(string))
			if err != nil {
				return nil, err
			}
			return pdfparser.DecodeUnicode(string(b)), nil
		case "uchr":
			return pdfparser.Uchr(input["code"].(float64)), nil
		case "uchr_inf":
			return pdfparser.Uchr(math.Inf(1)), nil
		case "uchr_nan":
			return pdfparser.Uchr(math.NaN()), nil
		default:
			return nil, fmt.Errorf("unknown helper %s", fn)
		}

	case "encoding.pdf_doc_to_utf8":
		b, err := hex.DecodeString(input["hex"].(string))
		if err != nil {
			return nil, err
		}
		return pdfparser.ConvertPDFDocToUTF8(b), nil

	case "encoding.object_translate":
		doc, _ := pdfparser.NewDocument()
		hdr, err := pdfparser.ParseHeader(input["header"].(string), doc, nil)
		if err != nil {
			return nil, err
		}
		enc := pdfparser.NewEncoding(doc, hdr)
		if err := enc.Init(); err != nil {
			return nil, err
		}
		trans := make(map[string]any)
		for _, c := range input["codes"].([]any) {
			code := int(c.(float64))
			r, ok := enc.TranslateChar(code)
			if ok {
				trans[strconv.Itoa(code)] = int(r)
			} else {
				trans[strconv.Itoa(code)] = nil
			}
		}
		return map[string]any{
			"details":      enc.Details(false),
			"translations": trans,
		}, nil

	case "filter.available":
		return pdfparser.AvailableFilters(), nil

	case "filter.decode":
		var data []byte
		switch {
		case input["data_hex"] != nil:
			b, err := hex.DecodeString(input["data_hex"].(string))
			if err != nil {
				return nil, err
			}
			data = b
		case input["data_flate_text"] != nil:
			var buf bytes.Buffer
			zw := zlib.NewWriter(&buf)
			_, _ = zw.Write([]byte(input["data_flate_text"].(string)))
			_ = zw.Close()
			data = buf.Bytes()
		case input["data_lzw_text"] != nil:
			data = encodeTestLZW([]byte(input["data_lzw_text"].(string)))
		case input["data_rle_text"] != nil:
			data = encodeTestRLE([]byte(input["data_rle_text"].(string)))
		case input["data_repeat_hex"] != nil:
			unit, err := hex.DecodeString(input["data_repeat_hex"].(string))
			if err != nil {
				return nil, err
			}
			data = bytes.Repeat(unit, int(input["repeat"].(float64)))
		default:
			s, _ := input["data"].(string)
			data = []byte(s)
		}
		limit := int64(floatOrZero(input["decode_memory_limit"]))
		decoded, err := pdfparser.DecodeFilter(input["filter"].(string), data, limit)
		if err != nil {
			return nil, err
		}
		var utf8Val any
		if utf8.Valid(decoded) {
			utf8Val = string(decoded)
		}
		return map[string]any{
			"hex":  hex.EncodeToString(decoded),
			"utf8": utf8Val,
		}, nil

	case "element.parse":
		kind := input["kind"].(string)
		raw := input["raw"].(string)
		doc, _ := pdfparser.NewDocument()
		offset := 0
		switch kind {
		case "header":
			hdr, err := pdfparser.ParseHeader(raw, doc, &offset)
			if err != nil {
				return map[string]any{"matched": false, "offset": offset}, nil
			}
			return map[string]any{"matched": true, "offset": offset, "details": hdr.Details(true)}, nil
		case "array":
			el, ok := pdfparser.ParseElementArray(raw, doc, &offset)
			if !ok {
				return map[string]any{"matched": false, "offset": offset}, nil
			}
			return map[string]any{"matched": true, "offset": offset, "string": el.String(), "details": el.Details(true)}, nil
		}
		var (
			el *pdfparser.Element
			ok bool
		)
		switch kind {
		case "date":
			el, ok = pdfparser.ParseElementDate(raw, doc, &offset)
		case "string":
			el, ok = pdfparser.ParseElementString(raw, doc, &offset)
		case "hexa":
			el, ok = pdfparser.ParseElementHexa(raw, doc, &offset)
		case "name":
			el, ok = pdfparser.ParseElementName(raw, doc, &offset)
		case "numeric":
			el, ok = pdfparser.ParseElementNumeric(raw, doc, &offset)
		case "boolean":
			el, ok = pdfparser.ParseElementBoolean(raw, doc, &offset)
		case "null":
			el, ok = pdfparser.ParseElementNull(raw, doc, &offset)
		case "xref":
			el, ok = pdfparser.ParseElementXRef(raw, doc, &offset)
		case "struct":
			el, ok = pdfparser.ParseElementStruct(raw, doc, &offset)
		default:
			return nil, fmt.Errorf("unknown element kind %s", kind)
		}
		if !ok {
			return map[string]any{"matched": false, "offset": offset}, nil
		}
		className := elementClassName(el.Kind())
		return map[string]any{
			"matched": true,
			"offset":  offset,
			"class":   className,
			"string":  el.String(),
			"content": el.Content(),
		}, nil

	default:
		return nil, fmt.Errorf("unknown conformance op: %s", op)
	}
}

func elementClassName(k pdfparser.ElementKind) string {
	switch k {
	case pdfparser.ElementKindDate:
		return "ElementDate"
	case pdfparser.ElementKindString, pdfparser.ElementKindHexa:
		return "ElementString"
	case pdfparser.ElementKindName:
		return "ElementName"
	case pdfparser.ElementKindNumeric:
		return "ElementNumeric"
	case pdfparser.ElementKindBoolean:
		return "ElementBoolean"
	case pdfparser.ElementKindNull:
		return "ElementNull"
	case pdfparser.ElementKindXRef:
		return "ElementXRef"
	case pdfparser.ElementKindArray:
		return "ElementArray"
	case pdfparser.ElementKindStruct:
		return "ElementStruct"
	default:
		return "ElementMissing"
	}
}

func encodeTextMatrices(tms []pdfparser.TextMatrix) []any {
	out := make([]any, 0, len(tms))
	for _, tm := range tms {
		m := []any{tm.Matrix[0], tm.Matrix[1], tm.Matrix[2], tm.Matrix[3], tm.Matrix[4], tm.Matrix[5]}
		if tm.HasFontInfo {
			out = append(out, []any{m, tm.Text, tm.FontID, tm.FontSize})
		} else {
			out = append(out, []any{m, tm.Text})
		}
	}
	return out
}

func floatOrZero(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func assertJSONEquivalent(t *testing.T, op string, got, want any) {
	t.Helper()
	gotRaw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal got: %v", err)
	}
	var gotNorm any
	if err := json.Unmarshal(gotRaw, &gotNorm); err != nil {
		t.Fatalf("unmarshal got: %v", err)
	}

	// For layout_tm ops, PHP sometimes emits numeric matrix coordinates as strings ("260");
	// normalize numeric strings inside the 6-element matrix to float64 before comparing.
	if op == "page.get_data_tm" || op == "page.get_text_xy" {
		want = normalizeMatrixFixture(want)
	}

	if !reflect.DeepEqual(gotNorm, want) {
		gotPretty, _ := json.MarshalIndent(gotNorm, "", "  ")
		wantPretty, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("mismatch:\nGOT:\n%s\nWANT:\n%s", gotPretty, wantPretty)
	}
}

func normalizeMatrixFixture(v any) any {
	rows, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(rows))
	for i, r := range rows {
		entry, ok := r.([]any)
		if !ok || len(entry) < 2 {
			out[i] = r
			continue
		}
		cp := make([]any, len(entry))
		copy(cp, entry)
		if mat, ok := entry[0].([]any); ok {
			matNorm := make([]any, len(mat))
			for j, mv := range mat {
				if s, ok := mv.(string); ok {
					if f, err := strconv.ParseFloat(s, 64); err == nil {
						matNorm[j] = f
						continue
					}
				}
				matNorm[j] = mv
			}
			cp[0] = matNorm
		}
		out[i] = cp
	}
	return out
}

// Synthetic test helpers matching build_pdfs.php encoders for filter.decode cases.
func encodeTestLZW(data []byte) []byte {
	codes := []int{256}
	dict := make(map[string]int, 512)
	for i := range 256 {
		dict[string([]byte{byte(i)})] = i
	}
	nextCode := 258
	w := ""
	for _, b := range data {
		wc := w + string([]byte{b})
		if _, ok := dict[wc]; ok {
			w = wc
		} else {
			codes = append(codes, dict[w])
			if nextCode < 511 {
				dict[wc] = nextCode
				nextCode++
			}
			w = string([]byte{b})
		}
	}
	if w != "" {
		codes = append(codes, dict[w])
	}
	codes = append(codes, 257)

	var out []byte
	var bitBuf uint32
	var bitLen uint
	for _, c := range codes {
		bitBuf = (bitBuf << 9) | uint32(c&0x1FF)
		bitLen += 9
		for bitLen >= 8 {
			bitLen -= 8
			out = append(out, byte((bitBuf>>bitLen)&0xFF))
		}
	}
	if bitLen > 0 {
		out = append(out, byte((bitBuf<<(8-bitLen))&0xFF))
	}
	return out
}

func encodeTestRLE(data []byte) []byte {
	var out []byte
	i := 0
	for i < len(data) {
		run := 1
		for i+run < len(data) && data[i+run] == data[i] && run < 128 {
			run++
		}
		if run >= 3 {
			out = append(out, byte(257-run), data[i])
			i += run
			continue
		}
		litStart := i
		litLen := 0
		for i < len(data) && litLen < 128 {
			if i+2 < len(data) && data[i] == data[i+1] && data[i] == data[i+2] {
				break
			}
			i++
			litLen++
		}
		out = append(out, byte(litLen-1))
		out = append(out, data[litStart:litStart+litLen]...)
	}
	out = append(out, 128)
	return out
}
