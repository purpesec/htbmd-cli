package academy

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// A missing or unrecognised price must never be interpreted as free. Unlike
// progress fields, prices cannot be rounded, negative or percentages.
type cubePrice struct {
	value *int
}

func (p *cubePrice) UnmarshalJSON(raw []byte) error {
	p.value = nil
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return nil
	}
	n, err := strconv.ParseUint(number.String(), 10, strconv.IntSize-1)
	if err == nil {
		v := int(n)
		p.value = &v
	}
	return nil
}

func (p cubePrice) free() bool { return p.value != nil && *p.value == 0 }

// FlexInt decodes a JSON integer, float (rounded), or quoted numeric string.
type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "%")
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			*f = FlexInt(math.Round(v))
		}
		return nil
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err == nil {
		*f = FlexInt(math.Round(v))
	}
	return nil
}

// FlexFloat decodes a JSON number or quoted numeric string.
type FlexFloat float64

func (f *FlexFloat) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "%")
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			*f = FlexFloat(v)
		}
		return nil
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err == nil {
		*f = FlexFloat(v)
	}
	return nil
}

// FlexCategory decodes a string or object with title/name.
type FlexCategory string

func (c *FlexCategory) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			*c = FlexCategory(strings.TrimSpace(s))
		}
		return nil
	}
	var obj struct {
		Title string `json:"title"`
		Name  string `json:"name"`
	}
	if json.Unmarshal(trimmed, &obj) == nil {
		if obj.Title != "" {
			*c = FlexCategory(strings.TrimSpace(obj.Title))
		} else {
			*c = FlexCategory(strings.TrimSpace(obj.Name))
		}
	}
	return nil
}

// FlexLabel decodes a string, number, or object with title/name.
type FlexLabel string

func (l *FlexLabel) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			*l = FlexLabel(strings.TrimSpace(s))
		}
		return nil
	}
	if trimmed[0] == '{' {
		var obj struct {
			Title string `json:"title"`
			Name  string `json:"name"`
		}
		if json.Unmarshal(trimmed, &obj) == nil {
			if obj.Title != "" {
				*l = FlexLabel(strings.TrimSpace(obj.Title))
			} else {
				*l = FlexLabel(strings.TrimSpace(obj.Name))
			}
		}
		return nil
	}
	*l = FlexLabel(string(trimmed))
	return nil
}
