package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// decodeJSONValue decodes exactly one JSON value and rejects trailing data,
// matching Python's json.loads() and Response.json() behavior. Numbers are
// kept as json.Number so IDs and exponent forms survive string conversion.
func decodeJSONValue(text string, out any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected data after top-level JSON value")
		}
		return err
	}
	return nil
}
