package remote

import (
	"encoding"
	"encoding/xml"
	"reflect"
	"slices"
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
		return isTooDeepList(value, depth)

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

// isTooDeepList returns TRUE if any item in a slice or array leads to a path that is longer than
// xmlMaxDepth levels.
func isTooDeepList(value reflect.Value, depth int) bool {

	// Bytes are written as text, not as a list of elements
	if value.Type().Elem().Kind() == reflect.Uint8 {
		return false
	}

	for index := range value.Len() {
		if isTooDeepValue(value.Index(index), depth+1) {
			return true
		}
	}

	return false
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

		if !isXMLField(field) {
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

	embedded, ok := embeddedStructType(field)

	if !ok {
		return reflect.Value{}, false
	}

	if value.Kind() != reflect.Pointer {
		return value, true
	}

	// encoding/xml reads the embedded TYPE even when the pointer is nil, so a type that embeds
	// itself overflows the stack with no value present. A zero value follows the same path.
	if value.IsNil() {
		return reflect.Zero(embedded), true
	}

	return value.Elem(), true
}

// isEndlessForXML returns TRUE if decoding XML into the result could recurse without limit, because
// of the way that its type refers to itself.
func isEndlessForXML(result any) bool {

	value := reflect.ValueOf(result)

	// encoding/xml refuses anything that is not a pointer
	if value.Kind() != reflect.Pointer {
		return false
	}

	value = value.Elem()

	// A pointer inside an interface is the real result
	if value.Kind() == reflect.Interface {
		value = value.Elem()
	}

	// RULE: A nil pointer or interface has no type, and asking for one panics
	if !value.IsValid() {
		return false
	}

	return isEndlessType(value.Type(), make(map[reflect.Type]bool))
}

// isEndlessType returns TRUE if encoding/xml could recurse without limit on this type, or on any
// type that it leads to. The visited map contains the types that are already checked.
func isEndlessType(typ reflect.Type, visited map[reflect.Type]bool) bool {

	if visited[typ] {
		return false
	}

	visited[typ] = true

	// A type that decodes itself decides what to do with its own fields
	if hasXMLUnmarshaler(typ) {
		return false
	}

	if isEndlessPath(typ, nil) {
		return true
	}

	switch typ.Kind() {

	case reflect.Pointer, reflect.Slice:
		return isEndlessType(typ.Elem(), visited)

	case reflect.Struct:
		for index := range typ.NumField() {

			field := typ.Field(index)

			if !isXMLField(field) {
				continue
			}

			if isEndlessType(field.Type, visited) {
				return true
			}
		}
	}

	// All good things must come to an end.
	return false
}

// hasXMLUnmarshaler returns TRUE if encoding/xml would call the type's own method to decode it.
func hasXMLUnmarshaler(typ reflect.Type) bool {

	pointer := reflect.PointerTo(typ)

	if pointer.Implements(reflect.TypeFor[xml.Unmarshaler]()) {
		return true
	}

	return pointer.Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
}

// isEndlessPath returns TRUE if the type leads back to a type in the path, using only the steps
// that encoding/xml takes without reading more of the document.
func isEndlessPath(typ reflect.Type, path []reflect.Type) bool {

	if slices.Contains(path, typ) {
		return true
	}

	path = append(path, typ)

	switch typ.Kind() {

	// Pointers and slices are followed to the value that they contain
	case reflect.Pointer, reflect.Slice:

		if hasXMLUnmarshaler(typ.Elem()) {
			return false
		}

		return isEndlessPath(typ.Elem(), path)

	// Embedded structs add their fields to this one
	case reflect.Struct:
		return isEndlessEmbed(typ, path)
	}

	return false
}

// isEndlessEmbed returns TRUE if any struct that this type embeds leads back to a type in the path.
func isEndlessEmbed(typ reflect.Type, path []reflect.Type) bool {

	for index := range typ.NumField() {

		field := typ.Field(index)

		if !isXMLField(field) {
			continue
		}

		embedded, ok := embeddedStructType(field)

		if !ok {
			continue
		}

		if isEndlessPath(embedded, path) {
			return true
		}
	}

	return false
}

// isXMLField returns TRUE if encoding/xml reads and writes this field.
func isXMLField(field reflect.StructField) bool {

	if field.Tag.Get("xml") == "-" {
		return false
	}

	return field.IsExported() || field.Anonymous
}

// embeddedStructType returns the type of the struct that a field embeds, directly or through a
// pointer. It returns FALSE for every other field.
func embeddedStructType(field reflect.StructField) (reflect.Type, bool) {

	if !field.Anonymous {
		return nil, false
	}

	result := field.Type

	if result.Kind() == reflect.Pointer {
		result = result.Elem()
	}

	return result, result.Kind() == reflect.Struct
}
