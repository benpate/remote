package remote

import (
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/benpate/derp"
	"github.com/stretchr/testify/require"
)

/******************************************
 * Test Types
 ******************************************/

// xmlNode is a list whose links are written as XML
type xmlNode struct {
	Name string   `xml:"name"`
	Next *xmlNode `xml:"next"`
}

// newXMLList returns a list that contains the given number of xmlNodes
func newXMLList(length int) *xmlNode {

	var result *xmlNode

	for range length {
		result = &xmlNode{Next: result}
	}

	return result
}

// xmlTree is a tree whose children are written as XML
type xmlTree struct {
	Children []xmlTree `xml:"child"`
}

// xmlAny contains a value of any type
type xmlAny struct {
	Value any `xml:"value"`
}

// xmlBytes contains a value that is written as text
type xmlBytes struct {
	Value []byte `xml:"value"`
}

// xmlPointer is a pointer that can point to itself
type xmlPointer *xmlPointer

// xmlSelfEmbedded embeds a pointer to its own type
type xmlSelfEmbedded struct {
	Name string
	*xmlSelfEmbedded
}

// XMLOnlyItself embeds a pointer to its own type, and has no other field
type XMLOnlyItself struct {
	*XMLOnlyItself
}

// xmlChild has links to its parent that are not written as XML
type xmlChild struct {
	Name   string    `xml:"name"`
	Parent *xmlChild `xml:"-"`
	parent *xmlChild
}

// xmlMarshaler refers to itself, and has a method that writes it as XML
type xmlMarshaler struct {
	Self *xmlMarshaler
}

// MarshalXML writes the value as a single element
func (value *xmlMarshaler) MarshalXML(encoder *xml.Encoder, _ xml.StartElement) error {
	return encoder.EncodeElement("custom", xml.StartElement{Name: xml.Name{Local: "marshaler"}})
}

// xmlTextMarshaler refers to itself, and has a method that writes it as text
type xmlTextMarshaler struct {
	Self *xmlTextMarshaler
}

// MarshalText writes the value as a single word
func (value xmlTextMarshaler) MarshalText() ([]byte, error) {
	return []byte("text"), nil
}

// XMLBase is embedded by xmlDerived
type XMLBase struct {
	Name string   `xml:"name"`
	Link *xmlNode `xml:"link"`
}

// xmlDerived embeds one struct directly
type xmlDerived struct {
	XMLBase
	Title string `xml:"title"`
}

// xmlDerivedPointer embeds one struct through a pointer
type xmlDerivedPointer struct {
	*XMLBase
	Title string `xml:"title"`
}

// XMLWord is an embedded type that is not a struct
type XMLWord string

// XMLTitle is an embedded type that is not a struct
type XMLTitle string

// xmlPrivateWord is an unexported embedded type that is not a struct
type xmlPrivateWord string

// xmlDerivedWord embeds two strings directly, and another through a pointer
type xmlDerivedWord struct {
	XMLWord
	xmlPrivateWord
	*XMLTitle
}

// xmlSelfSlice is a slice that contains itself
type xmlSelfSlice []xmlSelfSlice

// xmlSelfPointerSlice is a slice that contains pointers to itself
type xmlSelfPointerSlice []*xmlSelfPointerSlice

// XMLMutualOne embeds a type that embeds it
type XMLMutualOne struct {
	*XMLMutualTwo
}

// XMLMutualTwo embeds a type that embeds it
type XMLMutualTwo struct {
	*XMLMutualOne
}

// xmlSkipsSelf has a field that encoding/xml does not read
type xmlSkipsSelf struct {
	Name string       `xml:"name"`
	Skip xmlSelfSlice `xml:"-"`
	skip xmlSelfSlice
}

// xmlUnmarshalerSlice contains itself, and has a method that reads it from XML
type xmlUnmarshalerSlice []xmlUnmarshalerSlice

// UnmarshalXML adds one empty item for each element
func (value *xmlUnmarshalerSlice) UnmarshalXML(decoder *xml.Decoder, _ xml.StartElement) error {
	*value = append(*value, nil)
	return decoder.Skip()
}

// xmlTextUnmarshalerSlice contains itself, and has a method that reads it from text
type xmlTextUnmarshalerSlice []xmlTextUnmarshalerSlice

// UnmarshalText replaces the value with one empty item
func (value *xmlTextUnmarshalerSlice) UnmarshalText([]byte) error {
	*value = xmlTextUnmarshalerSlice{nil}
	return nil
}

/******************************************
 * Tests
 ******************************************/

// TestRequestBody_XMLRefersToItself verifies that a body that never ends returns an error
func TestRequestBody_XMLRefersToItself(t *testing.T) {

	check := func(name string, body any) {
		t.Helper()

		result, err := Post("https://example.com").XML(body).RequestBody()

		require.Error(t, err, name)
		require.True(t, derp.IsInternal(err), name)
		require.Nil(t, result, name)
	}

	node := &xmlNode{Name: "one"}
	node.Next = &xmlNode{Name: "two", Next: node}
	check("pointer", node)
	check("pointer inside a struct", *node)
	check("embedded struct", xmlDerived{XMLBase: XMLBase{Link: node}})
	check("embedded pointer", xmlDerivedPointer{XMLBase: &XMLBase{Link: node}})

	list := []any{"one", nil}
	list[1] = list
	check("slice", list)
	check("array", [2]any{"one", node})

	container := &xmlAny{}
	container.Value = container
	check("interface", container)

	var pointer xmlPointer
	pointer = &pointer
	check("pointer to itself", pointer)

	embedded := &xmlSelfEmbedded{Name: "one"}
	check("type that embeds itself, with a nil pointer", embedded)

	check("type that embeds only itself", XMLOnlyItself{})

	embedded.xmlSelfEmbedded = embedded
	check("type that embeds itself", embedded)
}

// TestSend_XMLRefersToItself verifies that Send returns the error, and does not contact the server
func TestSend_XMLRefersToItself(t *testing.T) {

	const secret = "correct-horse-battery-staple"

	node := &xmlNode{Name: secret}
	node.Next = node

	err := Post(unreachableURL).XML(node).Send()

	require.Contains(t, errorJSON(t, err), "refers to itself")
	requireNoSecret(t, err, secret)
}

// TestRequestBody_XMLStillEncodes verifies that the depth limit does not refuse a value that ends
func TestRequestBody_XMLStillEncodes(t *testing.T) {

	check := func(name string, body any) {
		t.Helper()

		expected, err := xml.Marshal(body)
		require.NoError(t, err, name)

		result, err := Post("https://example.com").XML(body).RequestBody()
		require.NoError(t, err, name)
		require.Equal(t, string(expected), string(result), name)
	}

	parent := &xmlChild{Name: "parent"}
	parent.Parent = parent
	parent.parent = parent
	check("parent links that are not written", parent)

	marshaler := &xmlMarshaler{}
	marshaler.Self = marshaler
	check("MarshalXML on a pointer", marshaler)
	check("MarshalXML inside a list", []*xmlMarshaler{marshaler})

	textMarshaler := &xmlTextMarshaler{}
	textMarshaler.Self = textMarshaler
	check("MarshalText", textMarshaler)

	word := XMLTitle("two")
	check("embedded struct", xmlDerived{XMLBase: XMLBase{Name: "one"}, Title: "two"})
	check("embedded pointer", xmlDerivedPointer{XMLBase: &XMLBase{Name: "one"}, Title: "two"})
	check("embedded nil pointer", xmlDerivedPointer{Title: "two"})
	check("embedded string", xmlDerivedWord{XMLWord: "one", xmlPrivateWord: "three", XMLTitle: &word})

	shared := &xmlNode{Name: "shared"}
	check("one value in two places", []*xmlNode{shared, shared})
	check("nil inside a list", []any{nil, (*xmlNode)(nil), "one"})
	check("bytes", xmlBytes{Value: []byte("one")})
	check("long list", make([]int, 2*xmlMaxDepth))
	check("nested list", xmlTree{Children: []xmlTree{{}, {Children: []xmlTree{{}}}}})
}

// TestIsTooDeepForXML_Limit verifies the depth at which a value is refused
func TestIsTooDeepForXML_Limit(t *testing.T) {

	// Each node is two levels deep: the pointer to it, and the field that contains the next one
	const longest = xmlMaxDepth / 2

	require.False(t, isTooDeepForXML(newXMLList(longest)))
	require.True(t, isTooDeepForXML(newXMLList(longest+1)))

	// The longest list that passes must also be one that encoding/xml can write
	_, err := xml.Marshal(newXMLList(longest))
	require.NoError(t, err)
}

// TestIsTooDeepForXML_Nil verifies that an empty body is not refused
func TestIsTooDeepForXML_Nil(t *testing.T) {
	require.False(t, isTooDeepForXML(nil))
	require.False(t, isTooDeepForXML((*xmlNode)(nil)))
}

// TestDecodeResponseBody_XMLEndless verifies that a type that encoding/xml cannot decode returns an error
func TestDecodeResponseBody_XMLEndless(t *testing.T) {

	const body = `<a k="1"><item/></a>`

	check := func(name string, result any) {
		t.Helper()

		err := newResponseTransaction(http.StatusOK, ContentTypeXML, body).decodeResponseBody([]byte(body), result)
		require.True(t, derp.IsInternal(err), name)
		require.ErrorContains(t, err, "refers to itself", name)

		// The error includes the response that arrived
		var httpError derp.HTTPError
		require.ErrorAs(t, err, &httpError, name)
		require.Equal(t, http.StatusOK, httpError.Response.StatusCode, name)
	}

	check("embeds itself", new(xmlSelfEmbedded))
	check("embeds only itself", new(XMLOnlyItself))
	check("embeds a type that embeds it", new(XMLMutualOne))
	check("list of a type that embeds itself", new([]xmlSelfEmbedded))
	check("pointer to a type that embeds itself", new(*xmlSelfEmbedded))
	check("slice of itself", new(xmlSelfSlice))
	check("slice of pointers to itself", new(xmlSelfPointerSlice))

	// These are safe until the document names the field, and the server decides that
	check("field", new(struct {
		Item xmlSelfSlice `xml:"item"`
	}))
	check("attribute", new(struct {
		Key xmlSelfSlice `xml:"k,attr"`
	}))
	check("pointer that points to itself", new(struct {
		Item xmlPointer `xml:"item"`
	}))

	var result any = new(xmlSelfSlice)
	check("inside an interface", &result)
}

// TestSend_XMLEndless verifies that a server cannot crash a caller who expected JSON
func TestSend_XMLEndless(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set(ContentType, request.URL.Query().Get("type"))
		_, _ = response.Write([]byte(request.URL.Query().Get("body"))) // a failed write fails the test below
	}))
	t.Cleanup(server.Close)

	var result xmlSelfSlice

	send := func(contentType string, body string) error {
		return Get(server.URL).
			AllowPrivateIPs(true).
			Query("type", contentType).
			Query("body", body).
			Result(&result).
			Send()
	}

	require.NoError(t, send(ContentTypeJSON, "[[],[[]]]"))
	require.Len(t, result, 2)

	require.ErrorContains(t, errors.Unwrap(errors.Unwrap(send(ContentTypeXML, "<a/>"))), "refers to itself")
}

// TestDecodeResponseBody_XMLStillDecodes verifies that a type that refers to itself safely is not refused
func TestDecodeResponseBody_XMLStillDecodes(t *testing.T) {

	const body = `<a><name>one</name><next><name>two</name></next><child><child></child></child></a>`

	check := func(name string, expected any, actual any) {
		t.Helper()

		require.NoError(t, xml.Unmarshal([]byte(body), expected), name)

		err := newResponseTransaction(http.StatusOK, ContentTypeXML, body).decodeResponseBody([]byte(body), actual)
		require.NoError(t, err, name)
		require.Equal(t, expected, actual, name)
		require.NotZero(t, reflect.ValueOf(actual).Elem().Interface(), name)
	}

	check("linked list", new(xmlNode), new(xmlNode))
	check("pointer to a linked list", new(*xmlNode), new(*xmlNode))
	check("tree", new(xmlTree), new(xmlTree))
	check("list of trees", new([]xmlTree), new([]xmlTree))
	check("embedded struct", new(xmlDerived), new(xmlDerived))
	check("embedded pointer", new(xmlDerivedPointer), new(xmlDerivedPointer))
	check("fields that are not read", &xmlSkipsSelf{skip: xmlSelfSlice{}}, &xmlSkipsSelf{skip: xmlSelfSlice{}})
	check("UnmarshalXML", new(xmlUnmarshalerSlice), new(xmlUnmarshalerSlice))
	check("UnmarshalXML inside a list", new([]xmlUnmarshalerSlice), new([]xmlUnmarshalerSlice))
	check("UnmarshalText", new(xmlTextUnmarshalerSlice), new(xmlTextUnmarshalerSlice))
}

// TestIsEndlessForXML_Nil verifies that a result with no type is left for encoding/xml to refuse
func TestIsEndlessForXML_Nil(t *testing.T) {
	require.False(t, isEndlessForXML(nil))
	require.False(t, isEndlessForXML(xmlSelfSlice{}))
	require.False(t, isEndlessForXML((*xmlSelfSlice)(nil)))
	require.False(t, isEndlessForXML(new(any)))
}
