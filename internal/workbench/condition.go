package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
)

// DefaultConditionBodyLimit is the business-condition response read limit.
const DefaultConditionBodyLimit int64 = 1 << 20

// AttemptCategory is the stable outcome of one executed request.
type AttemptCategory string

const (
	CategorySuccess          AttemptCategory = "success"
	CategoryTransportFailure AttemptCategory = "transport_failure"
	CategoryHTTPFailure      AttemptCategory = "http_failure"
	CategoryBusinessFailure  AttemptCategory = "business_failure"
)

// ConditionReason is the stable reason for a failed outcome.
type ConditionReason string

const (
	ReasonTransport     ConditionReason = "transport"
	ReasonHTTPStatus    ConditionReason = "http_status"
	ReasonInvalidJSON   ConditionReason = "invalid_json"
	ReasonNotJSONObject ConditionReason = "not_json_object"
	ReasonFieldMissing  ConditionReason = "field_missing"
	ReasonValueMismatch ConditionReason = "value_mismatch"
	ReasonBodyTooLarge  ConditionReason = "body_too_large"
)

// ClassifyInput is the data needed to classify one executed request.
type ClassifyInput struct {
	TransportFailed bool
	StatusCode      int
	Body            []byte
	BodyTruncated   bool
	Condition       *BusinessCondition
}

// AttemptResult is the classified outcome of one executed request.
type AttemptResult struct {
	Success  bool
	Category AttemptCategory
	Reason   ConditionReason
}

// ClassifyAttempt applies transport, HTTP, and business rules in order.
func ClassifyAttempt(input ClassifyInput) AttemptResult {
	if input.TransportFailed {
		return AttemptResult{Category: CategoryTransportFailure, Reason: ReasonTransport}
	}
	if input.StatusCode < 200 || input.StatusCode > 299 {
		return AttemptResult{Category: CategoryHTTPFailure, Reason: ReasonHTTPStatus}
	}
	if input.Condition == nil {
		return AttemptResult{Success: true, Category: CategorySuccess}
	}
	if input.BodyTruncated {
		return businessFailure(ReasonBodyTooLarge)
	}

	object, reason := decodeJSONObject(input.Body)
	if reason != "" {
		return businessFailure(reason)
	}
	actual, ok := object[input.Condition.Field]
	if !ok {
		return businessFailure(ReasonFieldMissing)
	}
	if !conditionValuesEqual(input.Condition.Value, actual) {
		return businessFailure(ReasonValueMismatch)
	}
	return AttemptResult{Success: true, Category: CategorySuccess}
}

func businessFailure(reason ConditionReason) AttemptResult {
	return AttemptResult{Category: CategoryBusinessFailure, Reason: reason}
}

func decodeJSONObject(body []byte) (map[string]any, ConditionReason) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, ReasonInvalidJSON
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, ReasonInvalidJSON
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, ReasonNotJSONObject
	}
	return object, ""
}

func conditionValuesEqual(expected, actual any) bool {
	if expected == nil || actual == nil {
		return expected == nil && actual == nil
	}
	if expectedNumber, ok := numberValue(expected); ok {
		actualNumber, ok := numberValue(actual)
		return ok && expectedNumber == actualNumber
	}
	switch typed := expected.(type) {
	case string:
		other, ok := actual.(string)
		return ok && other == typed
	case bool:
		other, ok := actual.(bool)
		return ok && other == typed
	}
	return false
}

func numberValue(value any) (float64, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := number.Float64()
		return parsed, err == nil
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(reflected.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(reflected.Uint()), true
	case reflect.Float32, reflect.Float64:
		return reflected.Float(), true
	}
	return 0, false
}
