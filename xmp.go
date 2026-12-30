package pdfparser

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// parseXMPPacket safely parses an XMP metadata XML packet per ISO 16684-1 and SPEC §3.5 & §4.3.4.
// External entities and DTD directives are ignored/rejected (no XXE or billion-laughs expansion).
// Malformed XML or packets exceeding limits are silently ignored (returning nil) so document
// parsing does not fail.
func parseXMPPacket(raw string, cfg Config) map[string]any {
	return readPacket(raw, cfg, nil, new(int))
}
func readPacket(raw string, cfg Config, report *error, total *int) map[string]any {
	record := func(kind LimitKind, limit, actual int64) {
		if report != nil {
			*report = &LimitError{Kind: kind, Limit: limit, Actual: actual}
		}
	}
	if raw == "" {
		return nil
	}
	maxBytes := cfg.MaxXMPBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxXMPBytes
	}
	if int64(len(raw)) > maxBytes {
		record(LimitXMPBytes, int64(maxBytes), int64(len(raw)))
		return nil
	}
	maxDepth := cfg.MaxXMPDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxXMPDepth
	}
	maxNodes := cfg.MaxXMPNodes
	if maxNodes <= 0 {
		maxNodes = DefaultMaxXMPNodes
	}

	// Build prefix lookup from xmlns:prefix="uri" attributes as we scan tokens,
	// because Go's encoding/xml resolves Space to the namespace URI rather than the prefix.
	dec := xml.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.Strict = true
	dec.Entity = map[string]string{} // disable custom entity expansion

	type xmpFrame struct {
		name        string // lowercased "prefix:local" or "" for ignored wrapper
		ignored     bool
		isList      bool
		hasChildren bool
		listItems   []any
		fields      map[string]any
		text        strings.Builder
		nsMap       map[string]string // URI -> lowercased prefix
	}

	rootFields := make(map[string]any)
	stack := []*xmpFrame{{
		name:   "",
		fields: rootFields,
		nsMap:  map[string]string{},
	}}
	nodeCount := 0

	lookupPrefix := func(uri string) string {
		for i := len(stack) - 1; i >= 0; i-- {
			if p, ok := stack[i].nsMap[uri]; ok {
				return p
			}
		}
		return ""
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Malformed XML is silently ignored per SPEC §3.5.
			return nil
		}

		switch t := tok.(type) {
		case xml.Directive:
			// Reject <!DOCTYPE ...> to prevent DTD/XXE/entity-expansion attacks.
			upper := strings.ToUpper(strings.TrimSpace(string(t)))
			if strings.HasPrefix(upper, "DOCTYPE") {
				return nil
			}

		case xml.StartElement:
			if len(stack) > maxDepth {
				record(LimitXMPDepth, int64(maxDepth), int64(len(stack)))
				return nil
			}
			*total++
			if cfg.MaxTotalXMPNodes > 0 && *total > cfg.MaxTotalXMPNodes {
				record(LimitTotalXMPNodes, int64(cfg.MaxTotalXMPNodes), int64(*total))
				return nil
			}
			nodeCount++
			if nodeCount > maxNodes {
				record(LimitXMPNodes, int64(maxNodes), int64(nodeCount))
				return nil
			}

			nsMap := make(map[string]string)
			for _, attr := range t.Attr {
				if attr.Name.Space == "xmlns" {
					nsMap[attr.Value] = strings.ToLower(attr.Name.Local)
				} else if attr.Name.Space == "" && attr.Name.Local == "xmlns" {
					nsMap[attr.Value] = ""
				}
			}

			// Push nsMap temporarily to resolve the element's own prefix.
			local := strings.ToLower(t.Name.Local)
			prefix := ""
			if t.Name.Space != "" {
				if p, ok := nsMap[t.Name.Space]; ok {
					prefix = p
				} else {
					prefix = lookupPrefix(t.Name.Space)
				}
			}
			fullName := local
			if prefix != "" {
				fullName = prefix + ":" + local
			}

			ignored := false
			isListItem := false
			if strings.HasPrefix(fullName, "x:") {
				ignored = true
			} else if strings.HasPrefix(fullName, "rdf:") {
				if fullName == "rdf:li" {
					isListItem = true
				} else {
					ignored = true
				}
			}

			// Mark nearest non-ignored ancestor as a container since it has a child element.
			for pIdx := len(stack) - 1; pIdx >= 1; pIdx-- {
				if !stack[pIdx].ignored {
					stack[pIdx].hasChildren = true
					break
				}
			}

			frame := &xmpFrame{
				name:    fullName,
				ignored: ignored,
				isList:  isListItem,
				nsMap:   nsMap,
			}
			stack = append(stack, frame)

			// Also capture non-namespace RDF attributes on rdf:Description as properties
			// (e.g. <rdf:Description pdf:Producer="...">), per ISO 16684-1 shorthand syntax.
			if fullName == "rdf:description" {
				for _, attr := range t.Attr {
					if attr.Name.Space == "xmlns" || attr.Name.Local == "xmlns" {
						continue
					}
					aPrefix := ""
					if attr.Name.Space != "" {
						if p, ok := nsMap[attr.Name.Space]; ok {
							aPrefix = p
						} else {
							aPrefix = lookupPrefix(attr.Name.Space)
						}
					}
					aLocal := strings.ToLower(attr.Name.Local)
					aFull := aLocal
					if aPrefix != "" {
						aFull = aPrefix + ":" + aLocal
					}
					if strings.HasPrefix(aFull, "rdf:") || strings.HasPrefix(aFull, "xml:") || strings.HasPrefix(aFull, "x:") {
						continue
					}
					*total++
					if cfg.MaxTotalXMPNodes > 0 && *total > cfg.MaxTotalXMPNodes {
						record(LimitTotalXMPNodes, int64(cfg.MaxTotalXMPNodes), int64(*total))
						return nil
					}
					nodeCount++
					if nodeCount > maxNodes {
						record(LimitXMPNodes, int64(maxNodes), int64(nodeCount))
						return nil
					}
					rootFields[aFull] = attr.Value
				}
			}

		case xml.CharData:
			if len(stack) > 1 {
				top := stack[len(stack)-1]
				if !top.ignored {
					top.text.Write(t)
				}
			}

		case xml.EndElement:
			if len(stack) <= 1 {
				return nil
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]

			if top.ignored {
				continue
			}

			// Determine finalized value for this element per SPEC §3.5:
			// - Empty or whitespace-only leaf elements (no child elements) are omitted.
			// - Container elements (with child elements) unwrap 1-element string lists
			//   or collapse empty collections to "".
			var val any
			trimmedText := strings.TrimSpace(top.text.String())
			switch {
			case len(top.listItems) > 0:
				if len(top.listItems) == 1 {
					if s, ok := top.listItems[0].(string); ok {
						val = s
					} else {
						val = top.listItems
					}
				} else {
					val = top.listItems
				}
			case len(top.fields) > 0:
				val = top.fields
			case trimmedText != "":
				val = trimmedText
			case top.hasChildren:
				val = ""
			default:
				// Empty leaf element: omit.
				continue
			}

			// Find nearest non-ignored ancestor (or root frame at stack[0]).
			parentIdx := len(stack) - 1
			for parentIdx > 0 && stack[parentIdx].ignored {
				parentIdx--
			}
			parent := stack[parentIdx]

			if top.isList {
				parent.listItems = append(parent.listItems, val)
			} else {
				if parent.fields == nil {
					parent.fields = make(map[string]any)
				}
				parent.fields[top.name] = val
			}
		}
	}

	if len(stack) != 1 {
		return nil
	}

	// Only merge packet if dc:format is absent or equals "application/pdf" (SPEC §3.5).
	if fmtVal, exists := rootFields["dc:format"]; exists {
		if s, ok := fmtVal.(string); ok && s != "application/pdf" {
			return nil
		}
	}

	return rootFields
}
