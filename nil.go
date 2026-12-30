package remote

import "reflect"

// isNil returns TRUE if the value is nil, or is an interface that contains a nil pointer or function.
func isNil(value any) bool {

	switch reflected := reflect.ValueOf(value); reflected.Kind() {

	case reflect.Invalid:
		return true

	case reflect.Pointer, reflect.Func:
		return reflected.IsNil()
	}

	return false
}
