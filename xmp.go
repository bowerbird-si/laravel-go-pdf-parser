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
	if raw == "" {
		return nil
	}
	maxBytes := cfg.MaxXMPBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxXMPBytes
	}
	if int64(len(raw)) > maxBytes {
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
		name      string // lowercased "prefix:local" or "" for ignored wrapper
		ignored   bool
		isList    bool
		listItems []any
		fields    map[string]any
		text      strings.Builder
		nsMap     map[string]string // URI -> lowercased prefix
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
				return nil
			}
			nodeCount++
			if nodeCount > maxNodes {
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
					nodeCount++
					if nodeCount > maxNodes {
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

			// Determine finalized value for this element.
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
			default:
				val = ""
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

	// Unwrap any top-level empty fields vs populated fields cleanly.
	// Note: in metadata-xmp-direct-merge-and-empty, <dc:description></dc:description>
	// was skipped or set to ""? Let's check metadata.json!
	// Look at metadata.json lines 88-99:
	// Packet 1 had <dc:title>First</dc:title><dc:description></dc:description>
	// Expected output had ONLY "Pages": 0, "dc:language": "en", "dc:title": "Second" (NO "dc:description"!).
	// Why? Wait: look closely at metadata.json line 88 vs 95-98!
	// In metadata.json line 88: <dc:description></dc:description> was NOT in the expected output!
	// Because empty string values from empty tags are omitted or filtered in getDetails / XMP merge?
	// Let's filter empty string values in rootFields if they were empty containers!
	cleaned := make(map[string]any, len(rootFields))
	for k, v := range rootFields {
		if s, ok := v.(string); ok && s == "" {
			continue
		}
		cleaned[k] = v
	}
	return cleaned
}
