package pdfparser

// Count tokens before allocating the element and command collections.
type workBudget struct {
	contentTokens                                 bool
	references, scanLimit, inlineLimit, formLimit int
	limit, scanned                                int
	checked                                       map[*Header]bool
	small                                         *[256]*Element
	values, forms, text                           int
	seen                                          map[*Object]bool
}

func charge(used *int, n, limit int, kind LimitKind) error {
	if n > limit-*used {
		return &LimitError{Kind: kind, Limit: int64(limit), Actual: int64(*used) + int64(n)}
	}
	*used += n
	return nil
}

const objectLimit = 1_500_000

func (b *workBudget) cap() int {
	if b.limit > 0 {
		return b.limit
	}
	return objectLimit
}
func newExtraction(d *Document) *extraction {
	x := new(extraction)
	if d != nil {
		x.decodeLimit = d.cfg.MaxTextDecodeBytes
		x.tokens.limit = d.cfg.MaxPageTokens
		x.tokens.scanLimit = d.cfg.MaxScanBytes
		x.tokens.inlineLimit = d.cfg.MaxInlineBytes
		x.tokens.formLimit = d.cfg.MaxForms
	}
	return x
}

func (b *workBudget) value() bool {
	if b == nil {
		return true
	}
	b.values++
	return b.values <= b.cap()
}
func (b *workBudget) err() error {
	if b != nil && b.values > b.cap() {
		return &LimitError{Kind: LimitValues, Limit: int64(b.cap()), Actual: int64(b.values)}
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
				n := len(v.str)
				if v.raw != nil {
					n = max(n, len(*v.raw))
				}
				sizes[id] += len(k) + n
			}
		}
	}
	expanded := 0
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
					if err := charge(&expanded, len(target.header.order), 8_000_000, LimitValues); err != nil {
						return err
					}
					if err := charge(&bytes, sizes[id], 128*1024*1024, LimitTotalDecodedBytes); err != nil {
						return err
					}
				}
			}
			stack = append(stack, el.Array()...)
			if el.Header() != nil {
				for _, v := range el.header.elements {
					stack = append(stack, v)
				}
			}
		}
	}
	return nil
}

type extraction struct {
	decoded, decodeLimit int
	tokens               workBudget
	output               int
	failure              error
}

func (x *extraction) accept(n int) bool {
	if x == nil {
		return true
	}
	if x.failure == nil {
		x.failure = charge(&x.output, n, 16<<20, LimitTextBytes)
	}
	return x.failure == nil
}
func (x *extraction) commands(data []byte) []Command {
	if x.failure != nil {
		return nil
	}
	cmds, err := tokenize(data, false, &x.tokens)
	x.failure = err
	return cmds
}
