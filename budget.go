package pdfparser

// Count tokens before allocating the element and command collections.
type workBudget struct{ values, forms, text int }

func charge(used *int, n, limit int, kind LimitKind) error {
	if n > limit-*used {
		return &LimitError{Kind: kind, Limit: int64(limit), Actual: int64(*used) + int64(n)}
	}
	*used += n
	return nil
}

func (b *workBudget) scan(data []byte, header bool) error {
	word := false
	marked := 0
	for i := 0; i < len(data); i++ {
		ch := data[i]
		if isPDFWhitespaceByte(ch) {
			word = false
			continue
		}
		if ch == '%' {
			for i < len(data) && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			word = false
			continue
		}
		delim := isPDFDelimiter(ch)
		if !delim && word {
			continue
		}
		if header && (i == 0 || data[i-1] != '/') && hasKeywordAt(data, i, "stream", DefaultPDFWhitespaces) {
			break
		}
		if !header && (i == 0 || data[i-1] != '/') {
			if hasKeywordAt(data, i, "BMC", DefaultPDFWhitespaces) || hasKeywordAt(data, i, "BDC", DefaultPDFWhitespaces) {
				marked++
				if marked > 256 {
					return &LimitError{Kind: LimitValues, Limit: 256, Actual: int64(marked)}
				}
			}
			if marked > 0 && hasKeywordAt(data, i, "EMC", DefaultPDFWhitespaces) {
				marked--
			}
		}
		if err := charge(&b.values, 1, 750000, LimitValues); err != nil {
			return err
		}
		word = !delim
		if ch == '(' {
			_, end, ok := scanLiteralStringBounds(data, i)
			if !ok {
				break
			}
			i = end - 1
		}
	}
	return nil
}

// Deep details resolve each reference to the immediate fields of its target.
func (b *workBudget) details(d *Document) error {
	sizes := make(map[string]int, len(d.objects))
	for id, o := range d.objects {
		if o.header == nil {
			continue
		}
		for k, v := range o.header.elements {
			if v != nil {
				sizes[id] += len(k) + max(len(v.str), len(v.raw))
			}
		}
	}
	bytes := 0
	var stack []*Element
	for _, o := range d.objects {
		if o.header == nil {
			continue
		}
		for _, v := range o.header.elements {
			stack = append(stack, v)
		}
		for len(stack) > 0 {
			el := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if el == nil {
				continue
			}
			if id, ok := el.RefID(); ok {
				if target := d.objects[id]; target != nil && target.header != nil {
					if err := charge(&b.values, len(target.header.order), 750000, LimitValues); err != nil {
						return err
					}
					if err := charge(&bytes, sizes[id], 128*1024*1024, LimitTotalDecodedBytes); err != nil {
						return err
					}
				}
			}
			stack = append(stack, el.arr...)
			if el.header != nil {
				for _, v := range el.header.elements {
					stack = append(stack, v)
				}
			}
		}
	}
	return nil
}
