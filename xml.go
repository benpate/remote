package remote

import (
	"encoding"
	"encoding/xml"
	"reflect"
)

// isTooDeepForXML returns TRUE if encoding the value as XML would recurse past xmlMaxDepth levels,
// which includes any value that refers to itself.
func isTooDeepForXML(value any) bool {
	return isTooDeepValue(reflect.ValueOf(value), 0)
}

// isTooDeepValue returns TRUE if any path through the value is longer than xmlMaxDepth levels.
// It follows the same paths that encoding/xml does.
func isTooDeepValue(value reflect.Value, depth int) bool {

	// Drill into interfaces and pointers.  A pointer can lead back to itself, so each one counts.
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {

		// The path ends here, because a nil value is not written
		if value.IsNil() {
			return false
		}

		if depth++; depth > xmlMaxDepth {
			return true
		}

		value = value.Elem()
	}

	// RULE: Stop at the depth limit, because a stack overflow cannot be recovered
	if depth > xmlMaxDepth {
		return true
	}

	// RULE: A nil body has no reflect.Value, and calling its methods panics
	if !value.IsValid() {
		return false
	}

	// A type that encodes itself decides which of its own values to follow
	if hasXMLMarshaler(value) {
		return false
	}

	switch value.Kind() {

	case reflect.Slice, reflect.Array:

		// Bytes are written as text, not as a list of elements
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return false
		}

		for index := range value.Len() {
			if isTooDeepValue(value.Index(index), depth+1) {
				return true
			}
		}

	case reflect.Struct:
		return isTooDeepStruct(value, depth)
	}

	// Turtles, but only so far down.
	return false
}

// hasXMLMarshaler returns TRUE if encoding/xml would call the value's own method to encode it.
func hasXMLMarshaler(value reflect.Value) bool {

	if canMarshalXML(value) {
		return true
	}

	// The method may be declared on the pointer, which encoding/xml finds when there is an address
	return value.CanAddr() && canMarshalXML(value.Addr())
}

// isTooDeepStruct returns TRUE if any field that encoding/xml would write leads to a path that is
// longer than xmlMaxDepth levels.
func isTooDeepStruct(value reflect.Value, depth int) bool {

	// RULE: Stop at the depth limit, because a stack overflow cannot be recovered
	if depth > xmlMaxDepth {
		return true
	}

	for index := range value.NumField() {

		field := value.Type().Field(index)

		// Skip the fields that encoding/xml skips
		if !field.IsExported() && !field.Anonymous {
			continue
		}

		if field.Tag.Get("xml") == "-" {
			continue
		}

		// An embedded struct adds its fields to this one
		if embedded, ok := embeddedStruct(field, value.Field(index)); ok {
			if isTooDeepStruct(embedded, depth+1) {
				return true
			}
			continue
		}

		if isTooDeepValue(value.Field(index), depth+1) {
			return true
		}
	}

	return false
}

// canMarshalXML returns TRUE if the value implements xml.Marshaler or encoding.TextMarshaler.
func canMarshalXML(value reflect.Value) bool {

	if !value.CanInterface() {
		return false
	}

	if _, ok := reflect.TypeAssert[xml.Marshaler](value); ok {
		return true
	}

	_, ok := reflect.TypeAssert[encoding.TextMarshaler](value)
	return ok
}

// embeddedStruct returns the struct that a field embeds, directly or through a pointer. It returns
// FALSE for every other field.
func embeddedStruct(field reflect.StructField, value reflect.Value) (reflect.Value, bool) {

	if !field.Anonymous {
		return reflect.Value{}, false
	}

	if field.Type.Kind() == reflect.Struct {
		return value, true
	}

	if field.Type.Kind() != reflect.Pointer {
		return reflect.Value{}, false
	}

	if field.Type.Elem().Kind() != reflect.Struct {
		return reflect.Value{}, false
	}

	// encoding/xml reads the embedded TYPE even when the pointer is nil, so a type that embeds
	// itself overflows the stack with no value present. A zero value follows the same path.
	if value.IsNil() {
		return reflect.Zero(field.Type.Elem()), true
	}

	return value.Elem(), true
}
