// Copyright 2014 Manu Martinez-Almeida.  All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// copy pasted from [github.com/gin-contrib/sse], modified a little

package sse

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// Server-Sent Events
// W3C Working Draft 29 October 2009
// http://www.w3.org/TR/2009/WD-eventsource-20091029/

const ContentType = "text/event-stream;charset=utf-8"

var (
	contentType = []string{ContentType}
	noCache     = []string{"no-cache"}
)

var fieldReplacer = strings.NewReplacer(
	"\n", "\\n",
	"\r", "\\r")

var dataReplacer = strings.NewReplacer(
	"\n", "\ndata:",
	"\r", "\\r")

type Event struct {
	Event string
	Id    string
	Retry uint
	Data  interface{}
}

func Encode(writer io.Writer, event Event) error {
	w := checkWriter(writer)
	idWritten := writeId(w, event.Id)
	eventWritten := writeEvent(w, event.Event)
	retryWritten := writeRetry(w, event.Retry)
	return writeData(w, event.Data, idWritten || eventWritten || retryWritten)
}

func writeId(w stringWriter, id string) bool {
	if len(id) > 0 {
		_, _ = w.WriteString("id:")
		_, _ = fieldReplacer.WriteString(w, id)
		_, _ = w.WriteString("\n")
	}
	return len(id) > 0
}

func writeEvent(w stringWriter, event string) bool {
	if len(event) > 0 {
		_, _ = w.WriteString("event:")
		_, _ = fieldReplacer.WriteString(w, event)
		_, _ = w.WriteString("\n")
	}
	return len(event) > 0
}

func writeRetry(w stringWriter, retry uint) bool {
	if retry > 0 {
		_, _ = w.WriteString("retry:")
		_, _ = w.WriteString(strconv.FormatUint(uint64(retry), 10))
		_, _ = w.WriteString("\n")
	}
	return retry > 0
}

func writeData(w stringWriter, data any, anyWritten bool) error {
	if data == nil {
		if anyWritten {
			_, _ = w.WriteString("\n")
		}
		return nil
	}

	_, _ = w.WriteString("data:")

	bData, ok := data.([]byte)
	if ok {
		_, _ = dataReplacer.WriteString(w, string(bData))
		_, _ = w.WriteString("\n\n")
		return nil
	}

	switch kindOfData(data) { //nolint:exhaustive
	case reflect.Struct, reflect.Slice, reflect.Map:
		err := json.NewEncoder(w).Encode(data)
		if err != nil {
			return err
		}
		_, _ = w.WriteString("\n")
	default:
		_, _ = dataReplacer.WriteString(w, fmt.Sprint(data))
		_, _ = w.WriteString("\n\n")
	}
	return nil
}

func (r Event) Render(w http.ResponseWriter) error {
	r.WriteContentType(w)
	return Encode(w, r)
}

func (r Event) WriteContentType(w http.ResponseWriter) {
	header := w.Header()
	header["Content-Type"] = contentType

	if _, exist := header["Cache-Control"]; !exist {
		header["Cache-Control"] = noCache
	}
}

func kindOfData(data any) reflect.Kind {
	value := reflect.ValueOf(data)
	valueType := value.Kind()
	if valueType == reflect.Pointer {
		valueType = value.Elem().Kind()
	}
	return valueType
}
