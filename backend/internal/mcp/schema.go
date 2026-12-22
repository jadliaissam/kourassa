package mcp

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Schema builders (JSON Schema 2020-12).

const schemaDialect = "https://json-schema.org/draft/2020-12/schema"

// input is a tool's input schema: an object of props, no other property.
func input(props Schema, required ...string) Schema {
	s := Schema{"$schema": schemaDialect, "type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// output is a tool's output schema: an object with at least props.
func output(props Schema, required ...string) Schema {
	s := Schema{"$schema": schemaDialect, "type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) Schema { return Schema{"type": "string", "description": desc} }

func id(desc string) Schema { return Schema{"type": "string", "format": "uuid", "description": desc} }

func enum(desc string, values ...string) Schema {
	return Schema{"type": "string", "enum": values, "description": desc}
}

func integer(desc string, lo, hi int) Schema {
	return Schema{"type": "integer", "minimum": lo, "maximum": hi, "description": desc}
}

func boolean(desc string) Schema { return Schema{"type": "boolean", "description": desc} }

// object is any object (its fields are the web app's, described in desc).
func object(desc string) Schema { return Schema{"type": "object", "description": desc} }

func nullableObject(desc string) Schema {
	return Schema{"type": []any{"object", "null"}, "description": desc}
}

// objects is an array of objects.
func objects(desc string) Schema {
	return Schema{"type": "array", "items": Schema{"type": "object"}, "description": desc}
}

var (
	limitArg  = integer("Page size (1 to 100, default 20).", 1, MaxLimit)
	cursorArg = Schema{"type": "string", "maxLength": 200, "description": "next_cursor of the previous page; omit for the first page."}
	nextOut   = Schema{"type": []any{"string", "null"}, "description": "Cursor of the next page, null at the end."}
)

// validate checks v against the subset of JSON Schema the tools use: type,
// properties, required, additionalProperties false, items, minItems,
// maxItems, enum, minimum, maximum, exclusiveMinimum, minLength, maxLength,
// pattern, format uuid and date-time.
func validate(s Schema, v any) error { return validateAt(s, v, "") }

func validateAt(s Schema, v any, path string) error {
	at := func(format string, a ...any) error {
		p := path
		if p == "" {
			p = "the arguments"
		}
		return fmt.Errorf("%s: %s", p, fmt.Sprintf(format, a...))
	}
	if t, ok := s["type"]; ok {
		var types []string
		switch x := t.(type) {
		case string:
			types = []string{x}
		case []any:
			for _, e := range x {
				types = append(types, e.(string))
			}
		case []string:
			types = x
		}
		if !slices.ContainsFunc(types, func(t string) bool { return isType(t, v) }) {
			return at("must be %s", strings.Join(types, " or "))
		}
	}
	if e, ok := s["enum"]; ok {
		var vals []string
		switch x := e.(type) {
		case []string:
			vals = x
		case []any:
			for _, y := range x {
				vals = append(vals, fmt.Sprint(y))
			}
		}
		sv, isStr := v.(string)
		if !isStr || !slices.Contains(vals, sv) {
			return at("must be one of %s", strings.Join(vals, ", "))
		}
	}
	switch x := v.(type) {
	case string:
		n := utf8.RuneCountInString(x)
		if m, ok := num(s["minLength"]); ok && float64(n) < m {
			return at("must have at least %v characters", m)
		}
		if m, ok := num(s["maxLength"]); ok && float64(n) > m {
			return at("must have at most %v characters", m)
		}
		if p, ok := s["pattern"].(string); ok {
			if r := patternOf(p); r == nil || !r.MatchString(x) {
				return at("must match %s", p)
			}
		}
		switch s["format"] {
		case "uuid":
			if _, err := uuid.Parse(x); err != nil || len(x) != 36 {
				return at("must be an id (uuid)")
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339Nano, x); err != nil {
				return at("must be an RFC 3339 date-time")
			}
		}
	case float64:
		if m, ok := num(s["minimum"]); ok && x < m {
			return at("must be at least %v", m)
		}
		if m, ok := num(s["maximum"]); ok && x > m {
			return at("must be at most %v", m)
		}
		if m, ok := num(s["exclusiveMinimum"]); ok && x <= m {
			return at("must be more than %v", m)
		}
	case map[string]any:
		props, _ := s["properties"].(Schema)
		for _, r := range required(s) {
			if _, ok := x[r]; !ok {
				return at("%s is required", r)
			}
		}
		for k, e := range x {
			ps, ok := props[k].(Schema)
			if !ok {
				if s["additionalProperties"] == false {
					return at("unknown argument %s", k)
				}
				continue
			}
			if err := validateAt(ps, e, join(path, k)); err != nil {
				return err
			}
		}
	case []any:
		if m, ok := num(s["minItems"]); ok && float64(len(x)) < m {
			return at("must have at least %v items", m)
		}
		if m, ok := num(s["maxItems"]); ok && float64(len(x)) > m {
			return at("must have at most %v items", m)
		}
		if is, ok := s["items"].(Schema); ok {
			for i, e := range x {
				if err := validateAt(is, e, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// patterns holds the compiled patterns of the tools' schemas, compiled
// when each tool is checked (compilePatterns, at start-up).
var patterns sync.Map

// compilePatterns compiles every pattern of schema s (its properties and
// items, at any depth): a bad one fails the tool's check, not a call.
func compilePatterns(s Schema) error {
	if p, ok := s["pattern"].(string); ok {
		if _, loaded := patterns.Load(p); !loaded {
			r, err := regexp.Compile(p)
			if err != nil {
				return fmt.Errorf("pattern %q: %w", p, err)
			}
			patterns.Store(p, r)
		}
	}
	if props, ok := s["properties"].(Schema); ok {
		for _, ps := range props {
			if sub, ok := ps.(Schema); ok {
				if err := compilePatterns(sub); err != nil {
					return err
				}
			}
		}
	}
	if is, ok := s["items"].(Schema); ok {
		return compilePatterns(is)
	}
	return nil
}

// patternOf is a pattern compiled by compilePatterns (nil: not compiled).
func patternOf(p string) *regexp.Regexp {
	if r, ok := patterns.Load(p); ok {
		return r.(*regexp.Regexp)
	}
	return nil
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func required(s Schema) []string {
	switch x := s["required"].(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

func isType(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f)
	}
	return false
}

// Validate checks v (decoded JSON) against s: tests check every tool's
// structuredContent against its outputSchema with it.
func Validate(s Schema, v any) error { return validate(s, v) }
