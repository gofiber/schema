// Copyright 2012 The Gorilla Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package schema

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"mime/multipart"
	"net"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	utils "github.com/gofiber/utils/v2"
)

type IntAlias int

type rudeBool bool

func (id *rudeBool) UnmarshalText(text []byte) error {
	value := string(text)
	switch {
	case strings.EqualFold("Yup", value):
		*id = true
	case strings.EqualFold("Nope", value):
		*id = false
	default:
		return errors.New("value must be yup or nope")
	}
	return nil
}

// All cases we want to cover, in a nutshell.
type S1 struct {
	F01 int         `schema:"f1"`
	F02 *int        `schema:"f2"`
	F03 []int       `schema:"f3"`
	F04 []*int      `schema:"f4"`
	F05 *[]int      `schema:"f5"`
	F06 *[]*int     `schema:"f6"`
	F07 S2          `schema:"f7"`
	F08 *S1         `schema:"f8"`
	F09 int         `schema:"-"`
	F10 []S1        `schema:"f10"`
	F11 []*S1       `schema:"f11"`
	F12 *[]S1       `schema:"f12"`
	F13 *[]*S1      `schema:"f13"`
	F14 int         `schema:"f14"`
	F15 IntAlias    `schema:"f15"`
	F16 []IntAlias  `schema:"f16"`
	F17 S19         `schema:"f17"`
	F18 rudeBool    `schema:"f18"`
	F19 *rudeBool   `schema:"f19"`
	F20 []rudeBool  `schema:"f20"`
	F21 []*rudeBool `schema:"f21"`
}

type LargeStructForBenchmark struct {
	F1 string   `schema:"f1"`
	F2 string   `schema:"f2"`
	F3 int      `schema:"f3"`
	F4 int      `schema:"f4"`
	F5 []string `schema:"f5"`
	F6 []int    `schema:"f6"`
	F7 float64  `schema:"f7"`
	F8 bool     `schema:"f8"`
	F9 struct {
		N1 time.Time `schema:"n1"`
		N2 string    `schema:"n2"`
	} `schema:"f9"`
}

// A simple struct for demonstration benchmarks
type SimpleStructForBenchmark struct {
	A string  `schema:"a"`
	B int     `schema:"b"`
	C bool    `schema:"c"`
	D float64 `schema:"d"`
	E struct {
		F float64 `schema:"f"`
	} `schema:"e"`
}

type S2 struct {
	F01 *[]*int `schema:"f1"`
}

type S19 [2]byte

func (id *S19) UnmarshalText(text []byte) error {
	buf, err := hex.DecodeString(string(text))
	if err != nil {
		return err
	}
	if len(buf) > len(*id) {
		return errors.New("out of range")
	}
	copy((*id)[:], buf)
	return nil
}

func TestAll(t *testing.T) {
	v := map[string][]string{
		"f1":             {"1"},
		"f2":             {"2"},
		"f3":             {"31", "32"},
		"f4":             {"41", "42"},
		"f5":             {"51", "52"},
		"f6":             {"61", "62"},
		"f7.f1":          {"71", "72"},
		"f8.f8.f7.f1":    {"81", "82"},
		"f9":             {"9"},
		"f10.0.f10.0.f6": {"101", "102"},
		"f10.0.f10.1.f6": {"103", "104"},
		"f11.0.f11.0.f6": {"111", "112"},
		"f11.0.f11.1.f6": {"113", "114"},
		"f12.0.f12.0.f6": {"121", "122"},
		"f12.0.f12.1.f6": {"123", "124"},
		"f13.0.f13.0.f6": {"131", "132"},
		"f13.0.f13.1.f6": {"133", "134"},
		"f14":            {},
		"f15":            {"151"},
		"f16":            {"161", "162"},
		"f17":            {"1a2b"},
		"f18":            {"yup"},
		"f19":            {"nope"},
		"f20":            {"nope", "yup"},
		"f21":            {"yup", "nope"},
	}
	f2 := 2
	f41, f42 := 41, 42
	f61, f62 := 61, 62
	f71, f72 := 71, 72
	f81, f82 := 81, 82
	f101, f102, f103, f104 := 101, 102, 103, 104
	f111, f112, f113, f114 := 111, 112, 113, 114
	f121, f122, f123, f124 := 121, 122, 123, 124
	f131, f132, f133, f134 := 131, 132, 133, 134
	var f151 IntAlias = 151
	var f161, f162 IntAlias = 161, 162
	var f152, f153 rudeBool = true, false
	e := S1{
		F01: 1,
		F02: &f2,
		F03: []int{31, 32},
		F04: []*int{&f41, &f42},
		F05: &[]int{51, 52},
		F06: &[]*int{&f61, &f62},
		F07: S2{
			F01: &[]*int{&f71, &f72},
		},
		F08: &S1{
			F08: &S1{
				F07: S2{
					F01: &[]*int{&f81, &f82},
				},
			},
		},
		F09: 0,
		F10: []S1{
			{
				F10: []S1{
					{F06: &[]*int{&f101, &f102}},
					{F06: &[]*int{&f103, &f104}},
				},
			},
		},
		F11: []*S1{
			{
				F11: []*S1{
					{F06: &[]*int{&f111, &f112}},
					{F06: &[]*int{&f113, &f114}},
				},
			},
		},
		F12: &[]S1{
			{
				F12: &[]S1{
					{F06: &[]*int{&f121, &f122}},
					{F06: &[]*int{&f123, &f124}},
				},
			},
		},
		F13: &[]*S1{
			{
				F13: &[]*S1{
					{F06: &[]*int{&f131, &f132}},
					{F06: &[]*int{&f133, &f134}},
				},
			},
		},
		F14: 0,
		F15: f151,
		F16: []IntAlias{f161, f162},
		F17: S19{0x1a, 0x2b},
		F18: f152,
		F19: &f153,
		F20: []rudeBool{f153, f152},
		F21: []*rudeBool{&f152, &f153},
	}

	s := &S1{}
	_ = NewDecoder().Decode(s, v)

	vals := func(values []*int) []int {
		r := make([]int, len(values))
		for k, v := range values {
			r[k] = *v
		}
		return r
	}

	if s.F01 != e.F01 {
		t.Errorf("f1: expected %v, got %v", e.F01, s.F01)
	}
	if s.F02 == nil {
		t.Errorf("f2: expected %v, got nil", *e.F02)
	} else if *s.F02 != *e.F02 {
		t.Errorf("f2: expected %v, got %v", *e.F02, *s.F02)
	}
	if s.F03 == nil {
		t.Errorf("f3: expected %v, got nil", e.F03)
	} else if len(s.F03) != 2 || s.F03[0] != e.F03[0] || s.F03[1] != e.F03[1] {
		t.Errorf("f3: expected %v, got %v", e.F03, s.F03)
	}
	if s.F04 == nil {
		t.Errorf("f4: expected %v, got nil", e.F04)
	} else {
		if len(s.F04) != 2 || *s.F04[0] != *e.F04[0] || *s.F04[1] != *e.F04[1] {
			t.Errorf("f4: expected %v, got %v", vals(e.F04), vals(s.F04))
		}
	}
	if s.F05 == nil {
		t.Errorf("f5: expected %v, got nil", e.F05)
	} else {
		sF05, eF05 := *s.F05, *e.F05
		if len(sF05) != 2 || sF05[0] != eF05[0] || sF05[1] != eF05[1] {
			t.Errorf("f5: expected %v, got %v", eF05, sF05)
		}
	}
	if s.F06 == nil {
		t.Errorf("f6: expected %v, got nil", vals(*e.F06))
	} else {
		sF06, eF06 := *s.F06, *e.F06
		if len(sF06) != 2 || *sF06[0] != *eF06[0] || *sF06[1] != *eF06[1] {
			t.Errorf("f6: expected %v, got %v", vals(eF06), vals(sF06))
		}
	}
	if s.F07.F01 == nil {
		t.Errorf("f7.f1: expected %v, got nil", vals(*e.F07.F01))
	} else {
		sF07, eF07 := *s.F07.F01, *e.F07.F01
		if len(sF07) != 2 || *sF07[0] != *eF07[0] || *sF07[1] != *eF07[1] {
			t.Errorf("f7.f1: expected %v, got %v", vals(eF07), vals(sF07))
		}
	}
	if s.F08 == nil {
		t.Errorf("f8: got nil")
	} else if s.F08.F08 == nil {
		t.Errorf("f8.f8: got nil")
	} else if s.F08.F08.F07.F01 == nil {
		t.Errorf("f8.f8.f7.f1: expected %v, got nil", vals(*e.F08.F08.F07.F01))
	} else {
		sF08, eF08 := *s.F08.F08.F07.F01, *e.F08.F08.F07.F01
		if len(sF08) != 2 || *sF08[0] != *eF08[0] || *sF08[1] != *eF08[1] {
			t.Errorf("f8.f8.f7.f1: expected %v, got %v", vals(eF08), vals(sF08))
		}
	}
	if s.F09 != e.F09 {
		t.Errorf("f9: expected %v, got %v", e.F09, s.F09)
	}
	if s.F10 == nil {
		t.Errorf("f10: got nil")
	} else if len(s.F10) != 1 {
		t.Errorf("f10: expected 1 element, got %v", s.F10)
	} else {
		if len(s.F10[0].F10) != 2 {
			t.Errorf("f10.0.f10: expected 1 element, got %v", s.F10[0].F10)
		} else {
			sF10, eF10 := *s.F10[0].F10[0].F06, *e.F10[0].F10[0].F06
			if sF10 == nil {
				t.Errorf("f10.0.f10.0.f6: expected %v, got nil", vals(eF10))
			} else {
				if len(sF10) != 2 || *sF10[0] != *eF10[0] || *sF10[1] != *eF10[1] {
					t.Errorf("f10.0.f10.0.f6: expected %v, got %v", vals(eF10), vals(sF10))
				}
			}
			sF10, eF10 = *s.F10[0].F10[1].F06, *e.F10[0].F10[1].F06
			if sF10 == nil {
				t.Errorf("f10.0.f10.0.f6: expected %v, got nil", vals(eF10))
			} else {
				if len(sF10) != 2 || *sF10[0] != *eF10[0] || *sF10[1] != *eF10[1] {
					t.Errorf("f10.0.f10.0.f6: expected %v, got %v", vals(eF10), vals(sF10))
				}
			}
		}
	}
	if s.F11 == nil {
		t.Errorf("f11: got nil")
	} else if len(s.F11) != 1 {
		t.Errorf("f11: expected 1 element, got %v", s.F11)
	} else {
		if len(s.F11[0].F11) != 2 {
			t.Errorf("f11.0.f11: expected 1 element, got %v", s.F11[0].F11)
		} else {
			sF11, eF11 := *s.F11[0].F11[0].F06, *e.F11[0].F11[0].F06
			if sF11 == nil {
				t.Errorf("f11.0.f11.0.f6: expected %v, got nil", vals(eF11))
			} else {
				if len(sF11) != 2 || *sF11[0] != *eF11[0] || *sF11[1] != *eF11[1] {
					t.Errorf("f11.0.f11.0.f6: expected %v, got %v", vals(eF11), vals(sF11))
				}
			}
			sF11, eF11 = *s.F11[0].F11[1].F06, *e.F11[0].F11[1].F06
			if sF11 == nil {
				t.Errorf("f11.0.f11.0.f6: expected %v, got nil", vals(eF11))
			} else {
				if len(sF11) != 2 || *sF11[0] != *eF11[0] || *sF11[1] != *eF11[1] {
					t.Errorf("f11.0.f11.0.f6: expected %v, got %v", vals(eF11), vals(sF11))
				}
			}
		}
	}
	if s.F12 == nil {
		t.Errorf("f12: got nil")
	} else if len(*s.F12) != 1 {
		t.Errorf("f12: expected 1 element, got %v", *s.F12)
	} else {
		sF12, eF12 := *s.F12, *e.F12
		if len(*sF12[0].F12) != 2 {
			t.Errorf("f12.0.f12: expected 1 element, got %v", *sF12[0].F12)
		} else {
			sF122, eF122 := *(*sF12[0].F12)[0].F06, *(*eF12[0].F12)[0].F06
			if sF122 == nil {
				t.Errorf("f12.0.f12.0.f6: expected %v, got nil", vals(eF122))
			} else {
				if len(sF122) != 2 || *sF122[0] != *eF122[0] || *sF122[1] != *eF122[1] {
					t.Errorf("f12.0.f12.0.f6: expected %v, got %v", vals(eF122), vals(sF122))
				}
			}
			sF122, eF122 = *(*sF12[0].F12)[1].F06, *(*eF12[0].F12)[1].F06
			if sF122 == nil {
				t.Errorf("f12.0.f12.0.f6: expected %v, got nil", vals(eF122))
			} else {
				if len(sF122) != 2 || *sF122[0] != *eF122[0] || *sF122[1] != *eF122[1] {
					t.Errorf("f12.0.f12.0.f6: expected %v, got %v", vals(eF122), vals(sF122))
				}
			}
		}
	}
	if s.F13 == nil {
		t.Errorf("f13: got nil")
	} else if len(*s.F13) != 1 {
		t.Errorf("f13: expected 1 element, got %v", *s.F13)
	} else {
		sF13, eF13 := *s.F13, *e.F13
		if len(*sF13[0].F13) != 2 {
			t.Errorf("f13.0.f13: expected 1 element, got %v", *sF13[0].F13)
		} else {
			sF132, eF132 := *(*sF13[0].F13)[0].F06, *(*eF13[0].F13)[0].F06
			if sF132 == nil {
				t.Errorf("f13.0.f13.0.f6: expected %v, got nil", vals(eF132))
			} else {
				if len(sF132) != 2 || *sF132[0] != *eF132[0] || *sF132[1] != *eF132[1] {
					t.Errorf("f13.0.f13.0.f6: expected %v, got %v", vals(eF132), vals(sF132))
				}
			}
			sF132, eF132 = *(*sF13[0].F13)[1].F06, *(*eF13[0].F13)[1].F06
			if sF132 == nil {
				t.Errorf("f13.0.f13.0.f6: expected %v, got nil", vals(eF132))
			} else {
				if len(sF132) != 2 || *sF132[0] != *eF132[0] || *sF132[1] != *eF132[1] {
					t.Errorf("f13.0.f13.0.f6: expected %v, got %v", vals(eF132), vals(sF132))
				}
			}
		}
	}
	if s.F14 != e.F14 {
		t.Errorf("f14: expected %v, got %v", e.F14, s.F14)
	}
	if s.F15 != e.F15 {
		t.Errorf("f15: expected %v, got %v", e.F15, s.F15)
	}
	if s.F16 == nil {
		t.Errorf("f16: nil")
	} else if len(s.F16) != len(e.F16) {
		t.Errorf("f16: expected len %d, got %d", len(e.F16), len(s.F16))
	} else if !reflect.DeepEqual(s.F16, e.F16) {
		t.Errorf("f16: expected %v, got %v", e.F16, s.F16)
	}
	if s.F17 != e.F17 {
		t.Errorf("f17: expected %v, got %v", e.F17, s.F17)
	}
	if s.F18 != e.F18 {
		t.Errorf("f18: expected %v, got %v", e.F18, s.F18)
	}
	if *s.F19 != *e.F19 {
		t.Errorf("f19: expected %v, got %v", *e.F19, *s.F19)
	}
	if s.F20 == nil {
		t.Errorf("f20: nil")
	} else if len(s.F20) != len(e.F20) {
		t.Errorf("f20: expected %v, got %v", e.F20, s.F20)
	} else if !reflect.DeepEqual(s.F20, e.F20) {
		t.Errorf("f20: expected %v, got %v", e.F20, s.F20)
	}
	if s.F21 == nil {
		t.Errorf("f21: nil")
	} else if len(s.F21) != len(e.F21) {
		t.Errorf("f21: expected length %d, got %d", len(e.F21), len(s.F21))
	} else if !reflect.DeepEqual(s.F21, e.F21) {
		t.Errorf("f21: expected %v, got %v", e.F21, s.F21)
	}
}

func BenchmarkAllDecode(b *testing.B) {
	v := map[string][]string{
		"f1":             {"1"},
		"f2":             {"2"},
		"f3":             {"31", "32"},
		"f4":             {"41", "42"},
		"f5":             {"51", "52"},
		"f6":             {"61", "62"},
		"f7.f1":          {"71", "72"},
		"f8.f8.f7.f1":    {"81", "82"},
		"f9":             {"9"},
		"f10.0.f10.0.f6": {"101", "102"},
		"f10.0.f10.1.f6": {"103", "104"},
		"f11.0.f11.0.f6": {"111", "112"},
		"f11.0.f11.1.f6": {"113", "114"},
		"f12.0.f12.0.f6": {"121", "122"},
		"f12.0.f12.1.f6": {"123", "124"},
		"f13.0.f13.0.f6": {"131", "132"},
		"f13.0.f13.1.f6": {"133", "134"},
	}

	decoder := NewDecoder()
	// f9 names a field tagged "-", which the decoder reports as unknown, as in TestAll. Any other
	// error means the loop measures less than the whole decode, so it is checked once here.
	if err := decoder.Decode(new(S1), v); !reflect.DeepEqual(err, MultiError{"f9": UnknownKeyError{Key: "f9"}}) {
		b.Fatalf("got %v, want only f9 reported unknown", err)
	}
	for b.Loop() {
		var s S1
		_ = decoder.Decode(&s, v)
	}
}

// ----------------------------------------------------------------------------

type S3 struct {
	F01 bool
	F02 float32
	F03 float64
	F04 int
	F05 int8
	F06 int16
	F07 int32
	F08 int64
	F09 string
	F10 uint
	F11 uint8
	F12 uint16
	F13 uint32
	F14 uint64
}

func TestDefaultConverters(t *testing.T) {
	v := map[string][]string{
		"F01": {"true"},
		"F02": {"4.2"},
		"F03": {"4.3"},
		"F04": {"-42"},
		"F05": {"-43"},
		"F06": {"-44"},
		"F07": {"-45"},
		"F08": {"-46"},
		"F09": {"foo"},
		"F10": {"42"},
		"F11": {"43"},
		"F12": {"44"},
		"F13": {"45"},
		"F14": {"46"},
	}
	e := S3{
		F01: true,
		F02: 4.2,
		F03: 4.3,
		F04: -42,
		F05: -43,
		F06: -44,
		F07: -45,
		F08: -46,
		F09: "foo",
		F10: 42,
		F11: 43,
		F12: 44,
		F13: 45,
		F14: 46,
	}
	s := &S3{}
	_ = NewDecoder().Decode(s, v)
	if s.F01 != e.F01 {
		t.Errorf("F01: expected %v, got %v", e.F01, s.F01)
	}
	if s.F02 != e.F02 {
		t.Errorf("F02: expected %v, got %v", e.F02, s.F02)
	}
	if s.F03 != e.F03 {
		t.Errorf("F03: expected %v, got %v", e.F03, s.F03)
	}
	if s.F04 != e.F04 {
		t.Errorf("F04: expected %v, got %v", e.F04, s.F04)
	}
	if s.F05 != e.F05 {
		t.Errorf("F05: expected %v, got %v", e.F05, s.F05)
	}
	if s.F06 != e.F06 {
		t.Errorf("F06: expected %v, got %v", e.F06, s.F06)
	}
	if s.F07 != e.F07 {
		t.Errorf("F07: expected %v, got %v", e.F07, s.F07)
	}
	if s.F08 != e.F08 {
		t.Errorf("F08: expected %v, got %v", e.F08, s.F08)
	}
	if s.F09 != e.F09 {
		t.Errorf("F09: expected %v, got %v", e.F09, s.F09)
	}
	if s.F10 != e.F10 {
		t.Errorf("F10: expected %v, got %v", e.F10, s.F10)
	}
	if s.F11 != e.F11 {
		t.Errorf("F11: expected %v, got %v", e.F11, s.F11)
	}
	if s.F12 != e.F12 {
		t.Errorf("F12: expected %v, got %v", e.F12, s.F12)
	}
	if s.F13 != e.F13 {
		t.Errorf("F13: expected %v, got %v", e.F13, s.F13)
	}
	if s.F14 != e.F14 {
		t.Errorf("F14: expected %v, got %v", e.F14, s.F14)
	}
}

func TestOn(t *testing.T) {
	v := map[string][]string{
		"F01": {"on"},
	}
	s := S3{}
	err := NewDecoder().Decode(&s, v)
	if err != nil {
		t.Fatal(err)
	}
	if !s.F01 {
		t.Fatal("Value was not set to true")
	}
}

// ----------------------------------------------------------------------------

func TestInlineStruct(t *testing.T) {
	s1 := &struct {
		F01 bool
	}{}
	s2 := &struct {
		F01 int
	}{}
	v1 := map[string][]string{
		"F01": {"true"},
	}
	v2 := map[string][]string{
		"F01": {"42"},
	}
	decoder := NewDecoder()
	_ = decoder.Decode(s1, v1)
	if s1.F01 != true {
		t.Errorf("s1: expected %v, got %v", true, s1.F01)
	}
	_ = decoder.Decode(s2, v2)
	if s2.F01 != 42 {
		t.Errorf("s2: expected %v, got %v", 42, s2.F01)
	}
}

// ----------------------------------------------------------------------------

type Foo struct {
	F01 int
	F02 Bar
	Bif []Baz
}

type Bar struct {
	F01 string
	F02 string
	F03 string
	F14 string
	S05 string
	Str string
}

type Baz struct {
	F99 []string
}

func TestSimpleExample(t *testing.T) {
	data := map[string][]string{
		"F01":       {"1"},
		"F02.F01":   {"S1"},
		"F02.F02":   {"S2"},
		"F02.F03":   {"S3"},
		"F02.F14":   {"S4"},
		"F02.S05":   {"S5"},
		"F02.Str":   {"Str"},
		"Bif.0.F99": {"A", "B", "C"},
	}

	e := &Foo{
		F01: 1,
		F02: Bar{
			F01: "S1",
			F02: "S2",
			F03: "S3",
			F14: "S4",
			S05: "S5",
			Str: "Str",
		},
		Bif: []Baz{
			{
				F99: []string{"A", "B", "C"},
			},
		},
	}

	s := &Foo{}
	_ = NewDecoder().Decode(s, data)

	if s.F01 != e.F01 {
		t.Errorf("F01: expected %v, got %v", e.F01, s.F01)
	}
	if s.F02.F01 != e.F02.F01 {
		t.Errorf("F02.F01: expected %v, got %v", e.F02.F01, s.F02.F01)
	}
	if s.F02.F02 != e.F02.F02 {
		t.Errorf("F02.F02: expected %v, got %v", e.F02.F02, s.F02.F02)
	}
	if s.F02.F03 != e.F02.F03 {
		t.Errorf("F02.F03: expected %v, got %v", e.F02.F03, s.F02.F03)
	}
	if s.F02.F14 != e.F02.F14 {
		t.Errorf("F02.F14: expected %v, got %v", e.F02.F14, s.F02.F14)
	}
	if s.F02.S05 != e.F02.S05 {
		t.Errorf("F02.S05: expected %v, got %v", e.F02.S05, s.F02.S05)
	}
	if s.F02.Str != e.F02.Str {
		t.Errorf("F02.Str: expected %v, got %v", e.F02.Str, s.F02.Str)
	}
	if len(s.Bif) != len(e.Bif) {
		t.Errorf("Bif len: expected %d, got %d", len(e.Bif), len(s.Bif))
	} else {
		if len(s.Bif[0].F99) != len(e.Bif[0].F99) {
			t.Errorf("Bif[0].F99 len: expected %d, got %d", len(e.Bif[0].F99), len(s.Bif[0].F99))
		}
	}
}

// ----------------------------------------------------------------------------

type S4 struct {
	F01 int64
	F02 float64
	F03 bool
	F04 rudeBool
}

func TestConversionError(t *testing.T) {
	data := map[string][]string{
		"F01": {"foo"},
		"F02": {"bar"},
		"F03": {"baz"},
		"F04": {"not-a-yes-or-nope"},
	}
	s := &S4{}
	e := NewDecoder().Decode(s, data)

	m := e.(MultiError)
	if len(m) != 4 {
		t.Errorf("Expected 3 errors, got %v", m)
	}
}

// ----------------------------------------------------------------------------

type S5 struct {
	F01 []string
}

func TestEmptyValue(t *testing.T) {
	data := map[string][]string{
		"F01": {"", "foo"},
	}
	s := &S5{}
	err := NewDecoder().Decode(s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if len(s.F01) != 1 {
		t.Errorf("Expected 1 values in F01")
	}
}

func TestEmptyValueZeroEmpty(t *testing.T) {
	data := map[string][]string{
		"F01": {"", "foo"},
	}
	s := S5{}
	d := NewDecoder()
	d.ZeroEmpty(true)
	err := d.Decode(&s, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.F01) != 2 {
		t.Errorf("Expected 1 values in F01")
	}
}

// ----------------------------------------------------------------------------

type S6 struct {
	id string
}

func TestUnexportedField(t *testing.T) {
	data := map[string][]string{
		"id": {"identifier"},
	}
	s := &S6{}
	err := NewDecoder().Decode(s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if s.id != "" {
		t.Errorf("Unexported field expected to be ignored")
	}
}

// ----------------------------------------------------------------------------

type S7 struct {
	ID string
}

func TestMultipleValues(t *testing.T) {
	data := map[string][]string{
		"ID": {"0", "1"},
	}

	s := S7{}
	err := NewDecoder().Decode(&s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if s.ID != "1" {
		t.Errorf("Last defined value must be used when multiple values for same field are provided")
	}
}

type S8 struct {
	ID string `json:"id"`
}

func TestSetAliasTag(t *testing.T) {
	data := map[string][]string{
		"id": {"foo"},
	}

	s := S8{}
	dec := NewDecoder()
	dec.SetAliasTag("json")
	err := dec.Decode(&s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if s.ID != "foo" {
		t.Fatalf("Bad value: got %q, want %q", s.ID, "foo")
	}
}

func TestSetAliasTagAfterCacheWarm(t *testing.T) {
	type aliased struct {
		ID string `schema:"schema_id" json:"json_id"`
	}

	dec := NewDecoder()

	var schemaTagged aliased
	err := dec.Decode(&schemaTagged, map[string][]string{
		"schema_id": {"schema"},
	})
	if err != nil {
		t.Fatalf("Failed to decode schema tag: %v", err)
	}

	dec.SetAliasTag("json")

	var jsonTagged aliased
	err = dec.Decode(&jsonTagged, map[string][]string{
		"json_id": {"json"},
	})
	if err != nil {
		t.Fatalf("Failed to decode json tag after alias change: %v", err)
	}
	if jsonTagged.ID != "json" {
		t.Fatalf("Bad value after alias change: got %q, want %q", jsonTagged.ID, "json")
	}
}

func TestZeroEmpty(t *testing.T) {
	data := map[string][]string{
		"F01": {""},
		"F03": {"true"},
	}
	s := S4{1, 1, false, false}
	d := NewDecoder()
	d.ZeroEmpty(true)

	err := d.Decode(&s, data)
	if err != nil {
		t.Fatal(err)
	}
	if s.F01 != 0 {
		t.Errorf("F01: got %v, want %v", s.F01, 0)
	}
	if s.F02 != 1 {
		t.Errorf("F02: got %v, want %v", s.F02, 1)
	}
	if s.F03 != true {
		t.Errorf("F03: got %v, want %v", s.F03, true)
	}
}

func TestNoZeroEmpty(t *testing.T) {
	data := map[string][]string{
		"F01": {""},
		"F03": {"true"},
	}
	s := S4{1, 1, false, false}
	d := NewDecoder()
	d.ZeroEmpty(false)
	err := d.Decode(&s, data)
	if err != nil {
		t.Fatal(err)
	}
	if s.F01 != 1 {
		t.Errorf("F01: got %v, want %v", s.F01, 1)
	}
	if s.F02 != 1 {
		t.Errorf("F02: got %v, want %v", s.F02, 1)
	}
	if s.F03 != true {
		t.Errorf("F03: got %v, want %v", s.F03, true)
	}
	if s.F04 != false {
		t.Errorf("F04: got %v, want %v", s.F04, false)
	}
}

// ----------------------------------------------------------------------------

type S9 struct {
	Id string
}

type S10 struct {
	S9
}

func TestEmbeddedField(t *testing.T) {
	data := map[string][]string{
		"Id": {"identifier"},
	}
	s := &S10{}
	err := NewDecoder().Decode(s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if s.Id != "identifier" {
		t.Errorf("Missing support for embedded fields")
	}
}

type S11 struct {
	S10
}

func TestMultipleLevelEmbeddedField(t *testing.T) {
	data := map[string][]string{
		"Id": {"identifier"},
	}
	s := &S11{}
	err := NewDecoder().Decode(s, data)
	if s.Id != "identifier" {
		t.Errorf("Missing support for multiple-level embedded fields (%v)", err)
	}
}

func TestInvalidPath(t *testing.T) {
	data := map[string][]string{
		"Foo.Bar": {"baz"},
	}
	s := S9{}
	err := NewDecoder().Decode(&s, data)
	expectedErr := `schema: invalid path "Foo.Bar"`
	if err.Error() != expectedErr {
		t.Fatalf("got %q, want %q", err, expectedErr)
	}
}

func TestInvalidPathIgnoreUnknownKeys(t *testing.T) {
	data := map[string][]string{
		"Foo.Bar": {"baz"},
	}
	s := S9{}
	dec := NewDecoder()
	dec.IgnoreUnknownKeys(true)
	err := dec.Decode(&s, data)
	if err != nil {
		t.Fatal(err)
	}
}

// ----------------------------------------------------------------------------

type S1NT struct {
	F1  int
	F2  *int
	F3  []int
	F4  []*int
	F5  *[]int
	F6  *[]*int
	F7  S2
	F8  *S1
	F9  int `schema:"-"`
	F10 []S1
	F11 []*S1
	F12 *[]S1
	F13 *[]*S1
}

func TestAllNT(t *testing.T) {
	v := map[string][]string{
		"f1":             {"1"},
		"f2":             {"2"},
		"f3":             {"31", "32"},
		"f4":             {"41", "42"},
		"f5":             {"51", "52"},
		"f6":             {"61", "62"},
		"f7.f1":          {"71", "72"},
		"f8.f8.f7.f1":    {"81", "82"},
		"f9":             {"9"},
		"f10.0.f10.0.f6": {"101", "102"},
		"f10.0.f10.1.f6": {"103", "104"},
		"f11.0.f11.0.f6": {"111", "112"},
		"f11.0.f11.1.f6": {"113", "114"},
		"f12.0.f12.0.f6": {"121", "122"},
		"f12.0.f12.1.f6": {"123", "124"},
		"f13.0.f13.0.f6": {"131", "132"},
		"f13.0.f13.1.f6": {"133", "134"},
	}
	f2 := 2
	f41, f42 := 41, 42
	f61, f62 := 61, 62
	f71, f72 := 71, 72
	f81, f82 := 81, 82
	f101, f102, f103, f104 := 101, 102, 103, 104
	f111, f112, f113, f114 := 111, 112, 113, 114
	f121, f122, f123, f124 := 121, 122, 123, 124
	f131, f132, f133, f134 := 131, 132, 133, 134
	e := S1NT{
		F1: 1,
		F2: &f2,
		F3: []int{31, 32},
		F4: []*int{&f41, &f42},
		F5: &[]int{51, 52},
		F6: &[]*int{&f61, &f62},
		F7: S2{
			F01: &[]*int{&f71, &f72},
		},
		F8: &S1{
			F08: &S1{
				F07: S2{
					F01: &[]*int{&f81, &f82},
				},
			},
		},
		F9: 0,
		F10: []S1{
			{
				F10: []S1{
					{F06: &[]*int{&f101, &f102}},
					{F06: &[]*int{&f103, &f104}},
				},
			},
		},
		F11: []*S1{
			{
				F11: []*S1{
					{F06: &[]*int{&f111, &f112}},
					{F06: &[]*int{&f113, &f114}},
				},
			},
		},
		F12: &[]S1{
			{
				F12: &[]S1{
					{F06: &[]*int{&f121, &f122}},
					{F06: &[]*int{&f123, &f124}},
				},
			},
		},
		F13: &[]*S1{
			{
				F13: &[]*S1{
					{F06: &[]*int{&f131, &f132}},
					{F06: &[]*int{&f133, &f134}},
				},
			},
		},
	}

	s := &S1NT{}
	_ = NewDecoder().Decode(s, v)

	vals := func(values []*int) []int {
		r := make([]int, len(values))
		for k, v := range values {
			r[k] = *v
		}
		return r
	}

	if s.F1 != e.F1 {
		t.Errorf("f1: expected %v, got %v", e.F1, s.F1)
	}
	if s.F2 == nil {
		t.Errorf("f2: expected %v, got nil", *e.F2)
	} else if *s.F2 != *e.F2 {
		t.Errorf("f2: expected %v, got %v", *e.F2, *s.F2)
	}
	if s.F3 == nil {
		t.Errorf("f3: expected %v, got nil", e.F3)
	} else if len(s.F3) != 2 || s.F3[0] != e.F3[0] || s.F3[1] != e.F3[1] {
		t.Errorf("f3: expected %v, got %v", e.F3, s.F3)
	}
	if s.F4 == nil {
		t.Errorf("f4: expected %v, got nil", e.F4)
	} else {
		if len(s.F4) != 2 || *s.F4[0] != *e.F4[0] || *s.F4[1] != *e.F4[1] {
			t.Errorf("f4: expected %v, got %v", vals(e.F4), vals(s.F4))
		}
	}
	if s.F5 == nil {
		t.Errorf("f5: expected %v, got nil", e.F5)
	} else {
		sF5, eF5 := *s.F5, *e.F5
		if len(sF5) != 2 || sF5[0] != eF5[0] || sF5[1] != eF5[1] {
			t.Errorf("f5: expected %v, got %v", eF5, sF5)
		}
	}
	if s.F6 == nil {
		t.Errorf("f6: expected %v, got nil", vals(*e.F6))
	} else {
		sF6, eF6 := *s.F6, *e.F6
		if len(sF6) != 2 || *sF6[0] != *eF6[0] || *sF6[1] != *eF6[1] {
			t.Errorf("f6: expected %v, got %v", vals(eF6), vals(sF6))
		}
	}
	if s.F7.F01 == nil {
		t.Errorf("f7.f1: expected %v, got nil", vals(*e.F7.F01))
	} else {
		sF7, eF7 := *s.F7.F01, *e.F7.F01
		if len(sF7) != 2 || *sF7[0] != *eF7[0] || *sF7[1] != *eF7[1] {
			t.Errorf("f7.f1: expected %v, got %v", vals(eF7), vals(sF7))
		}
	}
	if s.F8 == nil {
		t.Errorf("f8: got nil")
	} else if s.F8.F08 == nil {
		t.Errorf("f8.f8: got nil")
	} else if s.F8.F08.F07.F01 == nil {
		t.Errorf("f8.f8.f7.f1: expected %v, got nil", vals(*e.F8.F08.F07.F01))
	} else {
		sF8, eF8 := *s.F8.F08.F07.F01, *e.F8.F08.F07.F01
		if len(sF8) != 2 || *sF8[0] != *eF8[0] || *sF8[1] != *eF8[1] {
			t.Errorf("f8.f8.f7.f1: expected %v, got %v", vals(eF8), vals(sF8))
		}
	}
	if s.F9 != e.F9 {
		t.Errorf("f9: expected %v, got %v", e.F9, s.F9)
	}
	if s.F10 == nil {
		t.Errorf("f10: got nil")
	} else if len(s.F10) != 1 {
		t.Errorf("f10: expected 1 element, got %v", s.F10)
	} else {
		if len(s.F10[0].F10) != 2 {
			t.Errorf("f10.0.f10: expected 1 element, got %v", s.F10[0].F10)
		} else {
			sF10, eF10 := *s.F10[0].F10[0].F06, *e.F10[0].F10[0].F06
			if sF10 == nil {
				t.Errorf("f10.0.f10.0.f6: expected %v, got nil", vals(eF10))
			} else {
				if len(sF10) != 2 || *sF10[0] != *eF10[0] || *sF10[1] != *eF10[1] {
					t.Errorf("f10.0.f10.0.f6: expected %v, got %v", vals(eF10), vals(sF10))
				}
			}
			sF10, eF10 = *s.F10[0].F10[1].F06, *e.F10[0].F10[1].F06
			if sF10 == nil {
				t.Errorf("f10.0.f10.0.f6: expected %v, got nil", vals(eF10))
			} else {
				if len(sF10) != 2 || *sF10[0] != *eF10[0] || *sF10[1] != *eF10[1] {
					t.Errorf("f10.0.f10.0.f6: expected %v, got %v", vals(eF10), vals(sF10))
				}
			}
		}
	}
	if s.F11 == nil {
		t.Errorf("f11: got nil")
	} else if len(s.F11) != 1 {
		t.Errorf("f11: expected 1 element, got %v", s.F11)
	} else {
		if len(s.F11[0].F11) != 2 {
			t.Errorf("f11.0.f11: expected 1 element, got %v", s.F11[0].F11)
		} else {
			sF11, eF11 := *s.F11[0].F11[0].F06, *e.F11[0].F11[0].F06
			if sF11 == nil {
				t.Errorf("f11.0.f11.0.f6: expected %v, got nil", vals(eF11))
			} else {
				if len(sF11) != 2 || *sF11[0] != *eF11[0] || *sF11[1] != *eF11[1] {
					t.Errorf("f11.0.f11.0.f6: expected %v, got %v", vals(eF11), vals(sF11))
				}
			}
			sF11, eF11 = *s.F11[0].F11[1].F06, *e.F11[0].F11[1].F06
			if sF11 == nil {
				t.Errorf("f11.0.f11.0.f6: expected %v, got nil", vals(eF11))
			} else {
				if len(sF11) != 2 || *sF11[0] != *eF11[0] || *sF11[1] != *eF11[1] {
					t.Errorf("f11.0.f11.0.f6: expected %v, got %v", vals(eF11), vals(sF11))
				}
			}
		}
	}
	if s.F12 == nil {
		t.Errorf("f12: got nil")
	} else if len(*s.F12) != 1 {
		t.Errorf("f12: expected 1 element, got %v", *s.F12)
	} else {
		sF12, eF12 := *s.F12, *e.F12
		if len(*sF12[0].F12) != 2 {
			t.Errorf("f12.0.f12: expected 1 element, got %v", *sF12[0].F12)
		} else {
			sF122, eF122 := *(*sF12[0].F12)[0].F06, *(*eF12[0].F12)[0].F06
			if sF122 == nil {
				t.Errorf("f12.0.f12.0.f6: expected %v, got nil", vals(eF122))
			} else {
				if len(sF122) != 2 || *sF122[0] != *eF122[0] || *sF122[1] != *eF122[1] {
					t.Errorf("f12.0.f12.0.f6: expected %v, got %v", vals(eF122), vals(sF122))
				}
			}
			sF122, eF122 = *(*sF12[0].F12)[1].F06, *(*eF12[0].F12)[1].F06
			if sF122 == nil {
				t.Errorf("f12.0.f12.0.f6: expected %v, got nil", vals(eF122))
			} else {
				if len(sF122) != 2 || *sF122[0] != *eF122[0] || *sF122[1] != *eF122[1] {
					t.Errorf("f12.0.f12.0.f6: expected %v, got %v", vals(eF122), vals(sF122))
				}
			}
		}
	}
	if s.F13 == nil {
		t.Errorf("f13: got nil")
	} else if len(*s.F13) != 1 {
		t.Errorf("f13: expected 1 element, got %v", *s.F13)
	} else {
		sF13, eF13 := *s.F13, *e.F13
		if len(*sF13[0].F13) != 2 {
			t.Errorf("f13.0.f13: expected 1 element, got %v", *sF13[0].F13)
		} else {
			sF132, eF132 := *(*sF13[0].F13)[0].F06, *(*eF13[0].F13)[0].F06
			if sF132 == nil {
				t.Errorf("f13.0.f13.0.f6: expected %v, got nil", vals(eF132))
			} else {
				if len(sF132) != 2 || *sF132[0] != *eF132[0] || *sF132[1] != *eF132[1] {
					t.Errorf("f13.0.f13.0.f6: expected %v, got %v", vals(eF132), vals(sF132))
				}
			}
			sF132, eF132 = *(*sF13[0].F13)[1].F06, *(*eF13[0].F13)[1].F06
			if sF132 == nil {
				t.Errorf("f13.0.f13.0.f6: expected %v, got nil", vals(eF132))
			} else {
				if len(sF132) != 2 || *sF132[0] != *eF132[0] || *sF132[1] != *eF132[1] {
					t.Errorf("f13.0.f13.0.f6: expected %v, got %v", vals(eF132), vals(sF132))
				}
			}
		}
	}
}

// ----------------------------------------------------------------------------

type S12A struct {
	ID []int
}

func TestCSVSlice(t *testing.T) {
	data := map[string][]string{
		"ID": {"0,1"},
	}

	s := S12A{}
	err := NewDecoder().Decode(&s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if len(s.ID) != 2 {
		t.Errorf("Expected two values in the result list, got %+v", s.ID)
	}
	if s.ID[0] != 0 || s.ID[1] != 1 {
		t.Errorf("Expected []{0, 1} got %+v", s)
	}
}

type S12B struct {
	ID []string
}

// Decode should not split on , into a slice for string only
func TestCSVStringSlice(t *testing.T) {
	data := map[string][]string{
		"ID": {"0,1"},
	}

	s := S12B{}
	err := NewDecoder().Decode(&s, data)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if len(s.ID) != 1 {
		t.Errorf("Expected one value in the result list, got %+v", s.ID)
	}
	if s.ID[0] != "0,1" {
		t.Errorf("Expected []{0, 1} got %+v", s)
	}
}

// Invalid data provided by client should not panic (github issue 33)
func TestInvalidDataProvidedByClient(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Panicked calling decoder.Decode: %v", r)
		}
	}()

	type S struct {
		f string // nolint:unused
	}

	data := map[string][]string{
		"f.f": {"v"},
	}

	err := NewDecoder().Decode(new(S), data)
	if err == nil {
		t.Errorf("invalid path in decoder.Decode should return an error.")
	}
}

// underlying cause of error in issue 33
func TestInvalidPathInCacheParsePath(t *testing.T) {
	type S struct {
		f string // nolint:unused
	}

	typ := reflect.ValueOf(new(S)).Elem().Type()
	c := newCache()
	_, err := c.parsePath("f.f", typ)
	if err == nil {
		t.Errorf("invalid path in cache.parsePath should return an error.")
	}
}

func TestCacheParsePathInvalidPathCases(t *testing.T) {
	t.Parallel()

	type item struct {
		Value string `schema:"value"`
	}
	type payload struct {
		N1   []item `schema:"n1"`
		Name string `schema:"name"`
	}

	c := newCache()
	payloadType := reflect.TypeFor[payload]()

	tests := []struct {
		name string
		path string
		typ  reflect.Type
	}{
		{
			name: "non struct type",
			path: "name",
			typ:  reflect.TypeFor[int](),
		},
		{
			name: "unknown field",
			path: "missing",
			typ:  payloadType,
		},
		{
			name: "empty index segment",
			path: "n1..value",
			typ:  payloadType,
		},
		{
			name: "invalid index segment",
			path: "n1.x.value",
			typ:  payloadType,
		},
		{
			name: "trailing dot after index",
			path: "n1.0.",
			typ:  payloadType,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := c.parsePath(tt.path, tt.typ)
			if !errors.Is(err, errInvalidPath) {
				t.Fatalf("expected errInvalidPath for %q, got: %v", tt.path, err)
			}
		})
	}
}

// issue 32
func TestDecodeToTypedField(t *testing.T) {
	type Aa bool
	s1 := &struct{ Aa }{}
	v1 := map[string][]string{"Aa": {"true"}}
	err := NewDecoder().Decode(s1, v1)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	if s1.Aa != Aa(true) {
		t.Errorf("s1: expected %v, got %v", true, s1.Aa)
	}
}

// issue 37
func TestRegisterConverter(t *testing.T) {
	type Aa int
	type Bb int
	s1 := &struct {
		Aa
		Bb
	}{}
	decoder := NewDecoder()

	decoder.RegisterConverter(s1.Aa, func(s string) reflect.Value { return reflect.ValueOf(1) })
	decoder.RegisterConverter(s1.Bb, func(s string) reflect.Value { return reflect.ValueOf(2) })

	v1 := map[string][]string{"Aa": {"4"}, "Bb": {"5"}}
	err := decoder.Decode(s1, v1)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}

	if s1.Aa != Aa(1) {
		t.Errorf("s1.Aa: expected %v, got %v", 1, s1.Aa)
	}
	if s1.Bb != Bb(2) {
		t.Errorf("s1.Bb: expected %v, got %v", 2, s1.Bb)
	}
}

func TestRegisterConverterAfterCacheWarm(t *testing.T) {
	type custom int
	type payload struct {
		Value custom `schema:"value"`
	}

	decoder := NewDecoder()

	var warmed payload
	err := decoder.Decode(&warmed, map[string][]string{})
	if err != nil {
		t.Fatalf("Failed to warm decoder cache: %v", err)
	}

	decoder.RegisterConverter(custom(0), func(s string) reflect.Value {
		return reflect.ValueOf(custom(42))
	})

	var result payload
	err = decoder.Decode(&result, map[string][]string{
		"value": {"ignored"},
	})
	if err != nil {
		t.Fatalf("Failed to decode with registered converter after cache warm: %v", err)
	}
	if result.Value != custom(42) {
		t.Fatalf("Bad value: got %v, want %v", result.Value, custom(42))
	}
}

// Issue #40
func TestRegisterConverterSlice(t *testing.T) {
	decoder := NewDecoder()
	decoder.RegisterConverter([]string{}, func(input string) reflect.Value {
		return reflect.ValueOf(strings.Split(input, ","))
	})

	result := struct {
		Multiple []string `schema:"multiple"`
	}{}

	expected := []string{"one", "two", "three"}
	err := decoder.Decode(&result, map[string][]string{
		"multiple": {"one,two,three"},
	})
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}
	for i := range expected {
		if got, want := expected[i], result.Multiple[i]; got != want {
			t.Errorf("%d: got %s, want %s", i, got, want)
		}
	}
}

func TestRegisterConverterMap(t *testing.T) {
	decoder := NewDecoder()
	decoder.IgnoreUnknownKeys(false)
	decoder.RegisterConverter(map[string]string{}, func(input string) reflect.Value {
		m := make(map[string]string)
		for pair := range strings.SplitSeq(input, ",") {
			parts := strings.Split(pair, ":")
			switch len(parts) {
			case 2:
				m[parts[0]] = parts[1]
			}
		}
		return reflect.ValueOf(m)
	})

	result := struct {
		Multiple map[string]string `schema:"multiple"`
	}{}

	err := decoder.Decode(&result, map[string][]string{
		"multiple": {"a:one,b:two"},
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"a": "one", "b": "two"}
	for k, v := range expected {
		got, ok := result.Multiple[k]
		if !ok {
			t.Fatalf("got %v, want %v", result.Multiple, expected)
		}
		if got != v {
			t.Errorf("got %s, want %s", got, v)
		}
	}
}

type convECustom int

// parseConvECustom is a ConverterE for convECustom that wraps strconv's error.
func parseConvECustom(s string) (reflect.Value, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return reflect.Value{}, fmt.Errorf("convECustom %q: %w", s, err)
	}
	return reflect.ValueOf(convECustom(n)), nil
}

type convEPayload struct {
	Map     map[string]convECustom `schema:"map"`
	Ptr     *convECustom           `schema:"ptr"`
	Many    []convECustom          `schema:"many"`
	ManyPtr []*convECustom         `schema:"manyptr"`
	One     convECustom            `schema:"one"`
}

// conversionErrorAt returns the ConversionError err reports for key.
func conversionErrorAt(t *testing.T, err error, key string) ConversionError {
	t.Helper()
	var errs MultiError
	if !errors.As(err, &errs) || len(errs) != 1 {
		t.Fatalf("got %v, want a MultiError with one error", err)
	}
	var conv ConversionError
	if !errors.As(errs[key], &conv) {
		t.Fatalf("got %#v at %q, want a ConversionError", errs[key], key)
	}
	return conv
}

func TestRegisterConverterE(t *testing.T) {
	t.Parallel()

	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), parseConvECustom)

	var got convEPayload
	err := decoder.Decode(&got, map[string][]string{
		"one":     {"1"},
		"ptr":     {"2"},
		"many":    {"3", "4,5"},
		"manyptr": {"6"},
		"map.k":   {"7"},
	})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.One != 1 || got.Ptr == nil || *got.Ptr != 2 ||
		!slices.Equal(got.Many, []convECustom{3, 4, 5}) ||
		len(got.ManyPtr) != 1 || *got.ManyPtr[0] != 6 || got.Map["k"] != 7 {
		t.Fatalf("decoded %+v", got)
	}

	for _, tc := range []struct {
		key     string
		errKey  string
		values  []string
		wantBad string // the value the converter error must name
		index   int
	}{
		{key: "one", values: []string{"x"}, index: -1, wantBad: "x"},
		{key: "one", values: []string{"1", "y"}, index: -1, wantBad: "y"},
		{key: "ptr", values: []string{"x"}, index: -1, wantBad: "x"},
		{key: "many", values: []string{"1", "x"}, index: 1, wantBad: "x"},
		// A value that fails as a whole is retried split on commas; the
		// item that fails is the one reported, not the whole value.
		{key: "many", values: []string{"1,x"}, index: 0, wantBad: "x"},
		{key: "manyptr", values: []string{"2", "x"}, index: 1, wantBad: "x"},
		{key: "manyptr", values: []string{"1,x"}, index: 0, wantBad: "x"},
		{key: "map.k", values: []string{"x"}, index: -1, wantBad: "x"},
	} {
		t.Run(tc.key+"="+strings.Join(tc.values, "&"), func(t *testing.T) {
			t.Parallel()

			var s convEPayload
			err := decoder.Decode(&s, map[string][]string{tc.key: tc.values})
			conv := conversionErrorAt(t, err, tc.key)
			if conv.Key != tc.key || conv.Index != tc.index {
				t.Errorf("Key, Index = %q, %d, want %q, %d", conv.Key, conv.Index, tc.key, tc.index)
			}
			if !errors.Is(conv, strconv.ErrSyntax) {
				t.Fatalf("Err = %v, want errors.Is to reach strconv.ErrSyntax through the ConversionError", conv.Err)
			}
			if want := "convECustom " + strconv.Quote(tc.wantBad); !strings.Contains(conv.Err.Error(), want) {
				t.Errorf("Err = %q, want it to name %s", conv.Err, want)
			}
			if want := ". Details: " + conv.Err.Error(); !strings.HasSuffix(conv.Error(), want) {
				t.Errorf("Error() = %q, want it to end in %q", conv.Error(), want)
			}
		})
	}
}

func TestRegisterConverterEMessage(t *testing.T) {
	t.Parallel()

	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), parseConvECustom)
	var s convEPayload
	err := decoder.Decode(&s, map[string][]string{"one": {"x"}})
	conv := conversionErrorAt(t, err, "one")
	const want = `schema: error converting value for "one". Details: convECustom "x": strconv.Atoi: parsing "x": invalid syntax`
	if got := conv.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if conv.Type != reflect.TypeFor[convECustom]() {
		t.Fatalf("Type = %v, want convECustom", conv.Type)
	}
}

// A non-nil error fails the conversion even when a valid value comes with it.
func TestRegisterConverterEErrorWinsOverValue(t *testing.T) {
	t.Parallel()

	errReject := errors.New("rejected")
	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), func(string) (reflect.Value, error) {
		return reflect.ValueOf(convECustom(9)), errReject
	})
	for _, key := range []string{"one", "many", "manyptr"} {
		var s convEPayload
		err := decoder.Decode(&s, map[string][]string{key: {"1"}})
		if conv := conversionErrorAt(t, err, key); !errors.Is(conv.Err, errReject) {
			t.Fatalf("%s: Err = %v, want %v", key, conv.Err, errReject)
		}
		if s.One != 0 || s.Many != nil || s.ManyPtr != nil {
			t.Fatalf("%s: a failed conversion set %+v", key, s)
		}
	}
}

// An invalid value with a nil error fails as a Converter's invalid value does.
func TestRegisterConverterEInvalidWithoutError(t *testing.T) {
	t.Parallel()

	invalid := func(string) (reflect.Value, error) { return reflect.Value{}, nil }
	for _, key := range []string{"one", "many", "manyptr"} {
		decoder := NewDecoder()
		decoder.RegisterConverterE(convECustom(0), invalid)
		var s convEPayload
		errE := decoder.Decode(&s, map[string][]string{key: {"1"}})

		plain := NewDecoder()
		plain.RegisterConverter(convECustom(0), func(string) reflect.Value { return reflect.Value{} })
		errPlain := plain.Decode(&s, map[string][]string{key: {"1"}})

		convE, convPlain := conversionErrorAt(t, errE, key), conversionErrorAt(t, errPlain, key)
		if convE != convPlain || convE.Err != nil {
			t.Fatalf("%s: got %#v, want %#v", key, convE, convPlain)
		}
	}
}

// Registering a converter of either kind replaces one of the other kind.
func TestRegisterConverterEReplaces(t *testing.T) {
	t.Parallel()

	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), parseConvECustom)
	decoder.RegisterConverter(convECustom(0), func(string) reflect.Value { return reflect.ValueOf(convECustom(-1)) })
	var s convEPayload
	if err := decoder.Decode(&s, map[string][]string{"one": {"x"}}); err != nil || s.One != -1 {
		t.Fatalf("after RegisterConverter: One = %d, err = %v, want -1 and no error", s.One, err)
	}

	decoder.RegisterConverterE(convECustom(0), parseConvECustom)
	s = convEPayload{}
	err := decoder.Decode(&s, map[string][]string{"one": {"x"}})
	if conv := conversionErrorAt(t, err, "one"); !errors.Is(conv.Err, strconv.ErrSyntax) {
		t.Fatalf("after RegisterConverterE: Err = %v, want the ConverterE's error", conv.Err)
	}
}

// A nil function registers no converter, for either kind. The field decodes as
// its kind would without one.
func TestRegisterConverterENil(t *testing.T) {
	t.Parallel()

	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), parseConvECustom)
	decoder.RegisterConverterE(convECustom(0), nil)
	var s convEPayload
	if err := decoder.Decode(&s, map[string][]string{"one": {"5"}, "many": {"6"}}); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if s.One != 5 || !slices.Equal(s.Many, []convECustom{6}) {
		t.Fatalf("decoded %+v, want the builtin int conversion", s)
	}
	if decoder.cache.converter(reflect.TypeFor[convECustom]()) != nil {
		t.Fatal("a nil ConverterE reads back as a converter")
	}
}

// A ConverterE registered for a slice type converts the field as a whole.
func TestRegisterConverterESliceType(t *testing.T) {
	t.Parallel()

	errEmpty := errors.New("empty item")
	decoder := NewDecoder()
	decoder.RegisterConverterE([]string{}, func(input string) (reflect.Value, error) {
		parts := strings.Split(input, ";")
		if slices.Contains(parts, "") {
			return reflect.Value{}, errEmpty
		}
		return reflect.ValueOf(parts), nil
	})
	var s struct {
		Multiple []string `schema:"multiple"`
	}
	if err := decoder.Decode(&s, map[string][]string{"multiple": {"a;b"}}); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !slices.Equal(s.Multiple, []string{"a", "b"}) {
		t.Fatalf("Multiple = %q", s.Multiple)
	}
	err := decoder.Decode(&s, map[string][]string{"multiple": {"a;;b"}})
	if conv := conversionErrorAt(t, err, "multiple"); conv.Index != -1 || !errors.Is(conv.Err, errEmpty) {
		t.Fatalf("got %#v, want the converter's error for the whole field", conv)
	}
}

type convEItems []convEItem

// A converter registered for a slice-of-structs type converts the field as a
// whole too. A key naming an index below the field is an unknown key, so it
// sets no element past the converter and satisfies no required field.
func TestRegisterConverterESliceOfStructsType(t *testing.T) {
	t.Parallel()

	errEmpty := errors.New("empty item")
	split := func(input string) ([]convEItem, error) {
		var items []convEItem
		for v := range strings.SplitSeq(input, ";") {
			if v == "" {
				return nil, errEmpty
			}
			items = append(items, convEItem{V: v})
		}
		return items, nil
	}
	type form struct {
		Items convEItems  `schema:"items,required"`
		Ptr   *convEItems `schema:"ptr"`
		Plain []convEItem `schema:"plain"`
	}
	newDecoder := func(ignore bool) *Decoder {
		d := NewDecoder()
		d.IgnoreUnknownKeys(ignore)
		d.RegisterConverterE(convEItems{}, func(input string) (reflect.Value, error) {
			items, err := split(input)
			return reflect.ValueOf(convEItems(items)), err
		})
		d.RegisterConverterE([]convEItem{}, func(input string) (reflect.Value, error) {
			items, err := split(input)
			return reflect.ValueOf(items), err
		})
		return d
	}

	decoder := newDecoder(false)
	keys := []string{"items", "ptr", "plain"}
	values := []string{"a;b", "c", "d"}
	want := form{Items: convEItems{{"a"}, {"b"}}, Ptr: &convEItems{{"c"}}, Plain: []convEItem{{"d"}}}
	var got form
	if err := decoder.Decode(&got, map[string][]string{keys[0]: {values[0]}, keys[1]: {values[1]}, keys[2]: {values[2]}}); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Decode: got %+v, want %+v", got, want)
	}
	got = form{}
	if err := decoder.DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("DecodeValues: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeValues: got %+v, want %+v", got, want)
	}
	err := decoder.Decode(&got, map[string][]string{"items": {"a;;b"}})
	if conv := conversionErrorAt(t, err, "items"); conv.Index != -1 || !errors.Is(conv.Err, errEmpty) {
		t.Fatalf("got %#v, want the converter's error for the whole field", conv)
	}

	below := []string{"items.0", "items.0.v", "Items.00.V", "ptr.0.v", "plain.0.v", "plain.1"}
	belowValues := make([]string, len(below))
	src := map[string][]string{}
	for i, k := range below {
		belowValues[i] = "x"
		src[k] = belowValues[i : i+1]
	}
	for _, ignore := range []bool{false, true} {
		t.Run(fmt.Sprintf("IgnoreUnknownKeys(%v)", ignore), func(t *testing.T) {
			t.Parallel()

			d := newDecoder(ignore)
			check := func(t *testing.T, got form, err error) {
				t.Helper()
				if !reflect.DeepEqual(got, form{}) {
					t.Fatalf("got %+v, want nothing set past the converters", got)
				}
				unknown := below
				if ignore {
					unknown = nil
				}
				var errs MultiError
				if !errors.As(err, &errs) || len(errs) != len(unknown)+1 {
					t.Fatalf("got %v, want items missing and an unknown key error for each of %v", err, unknown)
				}
				if _, ok := errs["items"].(EmptyFieldError); !ok {
					t.Fatalf("items: got %v, want it missing", errs["items"])
				}
				for _, k := range unknown {
					if _, ok := errs[k].(UnknownKeyError); !ok {
						t.Fatalf("%s: got %v, want an unknown key error", k, errs[k])
					}
				}
			}

			var got form
			err := d.Decode(&got, src)
			check(t, got, err)
			got = form{}
			err = d.DecodeValues(&got, below, belowValues)
			check(t, got, err)
		})
	}
}

type S13 struct {
	Value []S14
}

type S14 struct {
	F1 string
	F2 string
}

func (n *S14) UnmarshalText(text []byte) error {
	textParts := strings.Split(string(text), " ")
	if len(textParts) < 2 {
		return errors.New("Not a valid name!")
	}

	n.F1, n.F2 = textParts[0], textParts[len(textParts)-1]
	return nil
}

type S15 struct {
	Value []S16
}

type S16 struct {
	F1 string
	F2 string
}

func TestCustomTypeSlice(t *testing.T) {
	data := map[string][]string{
		"Value.0": {"Louisa May Alcott"},
		"Value.1": {"Florence Nightingale"},
		"Value.2": {"Clara Barton"},
	}

	s := S13{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal(err)
	}

	if len(s.Value) != 3 {
		t.Fatalf("Expected 3 values in the result list, got %+v", s.Value)
	}
	if s.Value[0].F1 != "Louisa" || s.Value[0].F2 != "Alcott" {
		t.Errorf("Expected S14{'Louisa', 'Alcott'} got %+v", s.Value[0])
	}
	if s.Value[1].F1 != "Florence" || s.Value[1].F2 != "Nightingale" {
		t.Errorf("Expected S14{'Florence', 'Nightingale'} got %+v", s.Value[1])
	}
	if s.Value[2].F1 != "Clara" || s.Value[2].F2 != "Barton" {
		t.Errorf("Expected S14{'Clara', 'Barton'} got %+v", s.Value[2])
	}
}

func TestCustomTypeSliceWithError(t *testing.T) {
	data := map[string][]string{
		"Value.0": {"Louisa May Alcott"},
		"Value.1": {"Florence Nightingale"},
		"Value.2": {"Clara"},
	}

	s := S13{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err == nil {
		t.Error("Not detecting error in conversion")
	}
}

func TestNoTextUnmarshalerTypeSlice(t *testing.T) {
	data := map[string][]string{
		"Value.0": {"Louisa May Alcott"},
		"Value.1": {"Florence Nightingale"},
		"Value.2": {"Clara Barton"},
	}

	s := S15{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err == nil {
		t.Error("Not detecting when there's no converter")
	}
}

// ----------------------------------------------------------------------------

type S17 struct {
	Value S14
}

type S18 struct {
	Value S16
}

func TestCustomType(t *testing.T) {
	data := map[string][]string{
		"Value": {"Louisa May Alcott"},
	}

	s := S17{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal(err)
	}

	if s.Value.F1 != "Louisa" || s.Value.F2 != "Alcott" {
		t.Errorf("Expected S14{'Louisa', 'Alcott'} got %+v", s.Value)
	}
}

func TestCustomTypeWithError(t *testing.T) {
	data := map[string][]string{
		"Value": {"Louisa"},
	}

	s := S17{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err == nil {
		t.Error("Not detecting error in conversion")
	}
}

func TestNoTextUnmarshalerType(t *testing.T) {
	data := map[string][]string{
		"Value": {"Louisa May Alcott"},
	}

	s := S18{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err == nil {
		t.Error("Not detecting when there's no converter")
	}
}

func TestExpectedType(t *testing.T) {
	data := map[string][]string{
		"bools":   {"1", "a"},
		"date":    {"invalid"},
		"Foo.Bar": {"a", "b"},
	}

	type B struct {
		Bar *int
	}
	type A struct {
		Bools []bool    `schema:"bools"`
		Date  time.Time `schema:"date"`
		Foo   B
	}

	a := A{}

	err := NewDecoder().Decode(&a, data)

	e := err.(MultiError)["bools"].(ConversionError)
	if e.Type != reflect.TypeOf(false) && e.Index == 1 {
		t.Errorf("Expected bool, index: 1 got %+v, index: %d", e.Type, e.Index)
	}
	e = err.(MultiError)["date"].(ConversionError)
	if e.Type != reflect.TypeFor[time.Time]() {
		t.Errorf("Expected time.Time got %+v", e.Type)
	}
	e = err.(MultiError)["Foo.Bar"].(ConversionError)
	if e.Type != reflect.TypeFor[int]() {
		t.Errorf("Expected int got %+v", e.Type)
	}
}

type R1 struct {
	A string `schema:"a,required"`
	B struct {
		C int     `schema:"c,required"`
		D float64 `schema:"d"`
		E string  `schema:"e,required"`
	} `schema:"b"`
	F []string `schema:"f,required"`
	G []int    `schema:"g,othertag"`
	H bool     `schema:"h,required"`
}

func TestRequiredField(t *testing.T) {
	var a R1
	v := map[string][]string{
		"a":   {"bbb"},
		"b.c": {"88"},
		"b.d": {"9"},
		"f":   {""},
		"h":   {"true"},
	}
	err := NewDecoder().Decode(&a, v)
	if err == nil {
		t.Errorf("error nil, b.e is empty expect")
		return
	}
	// b.e empty
	v["b.e"] = []string{""} // empty string
	err = NewDecoder().Decode(&a, v)
	if err == nil {
		t.Errorf("error nil, b.e is empty expect")
		return
	}
	if expected := `b.e is empty`; err.Error() != expected {
		t.Errorf("got %q, want %q", err, expected)
	}

	// all fields ok
	v["b.e"] = []string{"nonempty"}
	err = NewDecoder().Decode(&a, v)
	if err != nil {
		t.Errorf("error: %v", err)
		return
	}

	// set f empty
	v["f"] = []string{}
	err = NewDecoder().Decode(&a, v)
	if err == nil {
		t.Errorf("error nil, f is empty expect")
		return
	}
	if expected := `f is empty`; err.Error() != expected {
		t.Errorf("got %q, want %q", err, expected)
	}
	v["f"] = []string{"nonempty"}

	// b.c type int with empty string
	v["b.c"] = []string{""}
	err = NewDecoder().Decode(&a, v)
	if err == nil {
		t.Errorf("error nil, b.c is empty expect")
		return
	}
	v["b.c"] = []string{"3"}

	// h type bool with empty string
	v["h"] = []string{""}
	err = NewDecoder().Decode(&a, v)
	if err == nil {
		t.Errorf("error nil, h is empty expect")
		return
	}
	if expected := `h is empty`; err.Error() != expected {
		t.Errorf("got %q, want %q", err, expected)
	}
}

type R2 struct {
	A struct {
		B int `schema:"b"`
	} `schema:"a,required"`
}

func TestRequiredStructFiled(t *testing.T) {
	v := map[string][]string{
		"a.b": {"3"},
	}
	var a R2
	err := NewDecoder().Decode(&a, v)
	if err != nil {
		t.Errorf("error: %v", err)
	}
}

type Node struct {
	Value int   `schema:"val,required"`
	Next  *Node `schema:"next,required"`
}

func TestRecursiveStruct(t *testing.T) {
	v := map[string][]string{
		"val":      {"1"},
		"next.val": {"2"},
	}
	var a Node
	err := NewDecoder().Decode(&a, v)
	if err != nil {
		t.Errorf("error: %v", err)
	}
}

func TestRequiredFieldIsMissingCorrectError(t *testing.T) {
	type RM1S struct {
		A string `schema:"rm1aa,required"`
		B string `schema:"rm1bb,required"`
	}
	type RM1 struct {
		RM1S
	}

	var a RM1
	v := map[string][]string{
		"rm1aa": {"aaa"},
	}
	expectedError := "RM1S.rm1bb is empty"
	err := NewDecoder().Decode(&a, v)
	if err.Error() != expectedError {
		t.Errorf("expected %v, got %v", expectedError, err)
	}
}

type AS1 struct {
	A int32 `schema:"a,required"`
	E int32 `schema:"e,required"`
}
type AS2 struct {
	AS1
	B string `schema:"b,required"`
}
type AS3 struct {
	C int32 `schema:"c"`
}

type AS4 struct {
	AS3
	D string `schema:"d"`
}

func TestAnonymousStructField(t *testing.T) {
	patterns := []map[string][]string{
		{
			"a": {"1"},
			"e": {"2"},
			"b": {"abc"},
		},
		{
			"AS1.a": {"1"},
			"AS1.e": {"2"},
			"b":     {"abc"},
		},
	}
	for _, v := range patterns {
		a := AS2{}
		err := NewDecoder().Decode(&a, v)
		if err != nil {
			t.Errorf("Decode failed %s, %#v", err, v)
			continue
		}
		if a.A != 1 {
			t.Errorf("A: expected %v, got %v", 1, a.A)
		}
		if a.E != 2 {
			t.Errorf("E: expected %v, got %v", 2, a.E)
		}
		if a.B != "abc" {
			t.Errorf("B: expected %v, got %v", "abc", a.B)
		}
		embedded := a.AS1
		if embedded.A != 1 {
			t.Errorf("AS1.A: expected %v, got %v", 1, embedded.A)
		}
		if embedded.E != 2 {
			t.Errorf("AS1.E: expected %v, got %v", 2, embedded.E)
		}
	}
	a := AS2{}
	err := NewDecoder().Decode(&a, map[string][]string{
		"e": {"2"},
		"b": {"abc"},
	})
	if err == nil {
		t.Errorf("error nil, a is empty expect")
	}
	patterns = []map[string][]string{
		{
			"c": {"1"},
			"d": {"abc"},
		},
		{
			"AS3.c": {"1"},
			"d":     {"abc"},
		},
	}
	for _, v := range patterns {
		a := AS4{}
		err := NewDecoder().Decode(&a, v)
		if err != nil {
			t.Errorf("Decode failed %s, %#v", err, v)
			continue
		}
		if a.C != 1 {
			t.Errorf("C: expected %v, got %v", 1, a.C)
		}
		if a.D != "abc" {
			t.Errorf("D: expected %v, got %v", "abc", a.D)
		}
		if embedded := a.AS3; embedded.C != 1 {
			t.Errorf("AS3.C: expected %v, got %v", 1, embedded.C)
		}
	}
}

func TestAmbiguousStructField(t *testing.T) {
	type I1 struct {
		X int
	}
	type I2 struct {
		I1
	}
	type B1 struct {
		X bool
	}
	type B2 struct {
		B1
	}
	type IB struct {
		I1
		B1
	}
	type S struct {
		I1
		I2
		B1
		B2
		IB
	}
	dst := S{}
	src := map[string][]string{
		"X":    {"123"},
		"IB.X": {"123"},
	}
	dec := NewDecoder()
	dec.IgnoreUnknownKeys(false)
	err := dec.Decode(&dst, src)
	e, ok := err.(MultiError)
	if !ok || len(e) != 2 {
		t.Errorf("Expected 2 errors, got %#v", err)
	}
	if expected := (UnknownKeyError{Key: "X"}); e["X"] != expected {
		t.Errorf("X: expected %#v, got %#v", expected, e["X"])
	}
	if expected := (UnknownKeyError{Key: "IB.X"}); e["IB.X"] != expected {
		t.Errorf("X: expected %#v, got %#v", expected, e["IB.X"])
	}
	dec.IgnoreUnknownKeys(true)
	err = dec.Decode(&dst, src)
	if err != nil {
		t.Errorf("Decode failed %v", err)
	}

	expected := S{
		I1: I1{X: 123},
		I2: I2{I1: I1{X: 234}},
		B1: B1{X: true},
		B2: B2{B1: B1{X: true}},
		IB: IB{I1: I1{X: 345}, B1: B1{X: true}},
	}
	patterns := []map[string][]string{
		{
			"I1.X":    {"123"},
			"I2.X":    {"234"},
			"B1.X":    {"true"},
			"B2.X":    {"1"},
			"IB.I1.X": {"345"},
			"IB.B1.X": {"on"},
		},
		{
			"I1.X":    {"123"},
			"I2.I1.X": {"234"},
			"B1.X":    {"true"},
			"B2.B1.X": {"1"},
			"IB.I1.X": {"345"},
			"IB.B1.X": {"on"},
		},
	}
	for _, src := range patterns {
		dst := S{}
		dec := NewDecoder()
		dec.IgnoreUnknownKeys(false)
		err := dec.Decode(&dst, src)
		if err != nil {
			t.Errorf("Decode failed %v, %#v", err, src)
		}
		if !reflect.DeepEqual(expected, dst) {
			t.Errorf("Expected %+v, got %+v", expected, dst)
		}
	}
}

func TestComprehensiveDecodingErrors(t *testing.T) {
	type I1 struct {
		V int  `schema:",required"`
		P *int `schema:",required"`
	}
	type I2 struct {
		I1
		J I1
	}
	type S1 struct {
		V string  `schema:"v,required"`
		P *string `schema:"p,required"`
	}
	type S2 struct {
		S1 `schema:"s"`
		T  S1 `schema:"t"`
	}
	type D struct {
		I2
		X S2 `schema:"x"`
		Y S2 `schema:"-"`
	}
	patterns := []map[string][]string{
		{
			"V":       {"invalid"}, // invalid
			"I2.I1.P": {},          // empty
			"I2.J.V":  {""},        // empty
			"I2.J.P":  {"123"},     // ok
			"x.s.v":   {""},        // empty
			"x.s.p":   {""},        // ok
			"x.t.v":   {"abc"},     // ok
			"x.t.p":   {},          // empty
			"Y.s.v":   {"ignored"}, // unknown
		},
		{
			"V":     {"invalid"}, // invalid
			"P":     {},          // empty
			"J.V":   {""},        // empty
			"J.P":   {"123"},     // ok
			"x.v":   {""},        // empty
			"x.p":   {""},        // ok
			"x.t.v": {"abc"},     // ok
			"x.t.p": {},          // empty
			"Y.s.v": {"ignored"}, // unknown
		},
	}
	for _, src := range patterns {
		dst := D{}
		dec := NewDecoder()
		dec.IgnoreUnknownKeys(false)
		err := dec.Decode(&dst, src)
		e, ok := err.(MultiError)
		if !ok || len(e) != 6 {
			t.Errorf("Expected 6 errors, got %#v", err)
		}
		if cerr, ok := e["V"].(ConversionError); !ok {
			t.Errorf("%s: expected %#v, got %#v", "I2.I1.V", ConversionError{Key: "V"}, cerr)
		}
		if key, expected := "I2.I1.P", (EmptyFieldError{Key: "I2.I1.P"}); e[key] != expected {
			t.Errorf("%s: expected %#v, got %#v", key, expected, e[key])
		}
		if key, expected := "I2.J.V", (EmptyFieldError{Key: "I2.J.V"}); e[key] != expected {
			t.Errorf("%s: expected %#v, got %#v", key, expected, e[key])
		}
		if key, expected := "x.s.v", (EmptyFieldError{Key: "x.s.v"}); e[key] != expected {
			t.Errorf("%s: expected %#v, got %#v", key, expected, e[key])
		}
		if key, expected := "x.t.p", (EmptyFieldError{Key: "x.t.p"}); e[key] != expected {
			t.Errorf("%s: expected %#v, got %#v", key, expected, e[key])
		}
		if key, expected := "Y.s.v", (UnknownKeyError{Key: "Y.s.v"}); e[key] != expected {
			t.Errorf("%s: expected %#v, got %#v", key, expected, e[key])
		}
		// J is promoted from the embedded I2 struct.
		if expected := 123; dst.J.P == nil || *dst.J.P != expected {
			t.Errorf("I2.J.P: expected %#v, got %#v", expected, dst.J.P)
		}
		// P is promoted from the embedded S1 inside X.
		if expected := ""; dst.X.P == nil || *dst.X.P != expected {
			t.Errorf("X.S1.P: expected %#v, got %#v", expected, dst.X.P)
		}
		if expected := "abc"; dst.X.T.V != expected {
			t.Errorf("X.T.V: expected %#v, got %#v", expected, dst.X.T.V)
		}
	}
}

// Test to ensure that a registered converter overrides the default text unmarshaler.
func TestRegisterConverterOverridesTextUnmarshaler(t *testing.T) {
	type MyTime time.Time
	s1 := &struct {
		MyTime
	}{}
	decoder := NewDecoder()

	ts := time.Date(2009, time.November, 10, 23, 0, 0, 0, time.UTC)
	decoder.RegisterConverter(s1.MyTime, func(s string) reflect.Value { return reflect.ValueOf(ts) })

	v1 := map[string][]string{"MyTime": {"4"}}
	err := decoder.Decode(s1, v1)
	if err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}

	if s1.MyTime != MyTime(ts) {
		t.Errorf("s1.Aa: expected %v, got %v", ts, s1.MyTime)
	}
}

// fromText unmarshals any text and marks the value as its own, so a test can
// tell it from what a registered converter returns.
type fromText string

func (f *fromText) UnmarshalText(text []byte) error {
	*f = fromText("text " + string(text))
	return nil
}

// fromTextStruct is fromText as a struct.
type fromTextStruct struct{ V string }

func (f *fromTextStruct) UnmarshalText(text []byte) error {
	f.V = "text " + string(text)
	return nil
}

// A registered converter overrides the type's encoding.TextUnmarshaler for the
// elements of a slice as it does for a single value. A value the converter
// refuses fails its key, and an element is what the converter returns. This
// holds for a slice that is a field, behind a pointer or a map value, and for
// slices of values and of pointers.
func TestRegisterConverterOverridesTextUnmarshalerInSlices(t *testing.T) {
	t.Parallel()

	type S struct {
		One      fromText                     `schema:"one"`
		Ptr      *fromText                    `schema:"ptr"`
		Map      map[string]fromText          `schema:"map"`
		List     []fromText                   `schema:"list"`
		Ptrs     []*fromText                  `schema:"ptrs"`
		PList    *[]fromText                  `schema:"plist"`
		PPtrs    *[]*fromText                 `schema:"pptrs"`
		Lists    map[string][]fromText        `schema:"lists"`
		PLists   map[string][]*fromText       `schema:"plists"`
		Structs  []fromTextStruct             `schema:"structs"`
		SLists   map[string][]fromTextStruct  `schema:"slists"`
		SPLists  map[string][]*fromTextStruct `schema:"splists"`
		SPtrList map[string]*[]fromTextStruct `schema:"sptrlist"`
	}
	errRefused := errors.New("refused")
	d := NewDecoder()
	d.RegisterConverterE(fromText(""), func(s string) (reflect.Value, error) {
		if s == "bad" {
			return reflect.Value{}, errRefused
		}
		return reflect.ValueOf(fromText("conv " + s)), nil
	})
	d.RegisterConverterE(fromTextStruct{}, func(s string) (reflect.Value, error) {
		if s == "bad" {
			return reflect.Value{}, errRefused
		}
		return reflect.ValueOf(fromTextStruct{V: "conv " + s}), nil
	})
	keys := []string{
		"one", "ptr", "map.k", "list", "ptrs", "plist", "pptrs", "lists.k", "plists.k",
		"structs.0", "slists.k", "splists.k", "sptrlist.k",
	}
	for _, key := range keys {
		// The refused value comes last, as a single value takes the last one.
		values := []string{"ok", "bad"}
		for name, err := range map[string]error{
			"Decode":       d.Decode(new(S), map[string][]string{key: values}),
			"DecodeValues": d.DecodeValues(new(S), []string{key, key}, values),
		} {
			var me MultiError
			if !errors.As(err, &me) || !errors.Is(me[key], errRefused) {
				t.Errorf("%s, %s: got %v, want the converter's error", name, key, err)
			}
		}
	}

	src := make(map[string][]string, len(keys))
	for _, key := range keys {
		src[key] = []string{"ok"}
	}
	var s S
	if err := d.Decode(&s, src); err != nil {
		t.Fatal(err)
	}
	one, st := fromText("conv ok"), fromTextStruct{V: "conv ok"}
	want := S{
		One:      one,
		Ptr:      &one,
		Map:      map[string]fromText{"k": one},
		List:     []fromText{one},
		Ptrs:     []*fromText{&one},
		PList:    &[]fromText{one},
		PPtrs:    &[]*fromText{&one},
		Lists:    map[string][]fromText{"k": {one}},
		PLists:   map[string][]*fromText{"k": {&one}},
		Structs:  []fromTextStruct{st},
		SLists:   map[string][]fromTextStruct{"k": {st}},
		SPLists:  map[string][]*fromTextStruct{"k": {&st}},
		SPtrList: map[string]*[]fromTextStruct{"k": {st}},
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v, want every value from the converter", s)
	}
}

type S20E string

func (e *S20E) UnmarshalText(text []byte) error {
	*e = S20E("x")
	return nil
}

type S20 []S20E

func (s *S20) UnmarshalText(text []byte) error {
	*s = S20{"a", "b", "c"}
	return nil
}

// Test to ensure that when a custom type based on a slice implements an
// encoding.TextUnmarshaler interface that it takes precedence over any
// implementations by its elements.
func TestTextUnmarshalerTypeSlice(t *testing.T) {
	data := map[string][]string{
		"Value": {"a,b,c"},
	}
	s := struct {
		Value S20
	}{}
	decoder := NewDecoder()
	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}
	expected := S20{"a", "b", "c"}
	if !reflect.DeepEqual(expected, s.Value) {
		t.Errorf("Expected %v errors, got %v", expected, s.Value)
	}
}

type S21E struct{ ElementValue string }

func (e *S21E) UnmarshalText(text []byte) error {
	*e = S21E{"x"}
	return nil
}

type S21 []S21E

func (s *S21) UnmarshalText(text []byte) error {
	*s = S21{{"a"}}
	return nil
}

type S21B []S21E

// Test to ensure that if custom type base on a slice of structs implements an
// encoding.TextUnmarshaler interface it is unaffected by the special path
// requirements imposed on a slice of structs.
func TestTextUnmarshalerTypeSliceOfStructs(t *testing.T) {
	data := map[string][]string{
		"Value": {"raw a"},
	}
	// Implements encoding.TextUnmarshaler, should not throw invalid path
	// error.
	s := struct {
		Value S21
	}{}
	decoder := NewDecoder()
	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}
	expected := S21{{"a"}}
	if !reflect.DeepEqual(expected, s.Value) {
		t.Errorf("Expected %v errors, got %v", expected, s.Value)
	}
	// Does not implement encoding.TextUnmarshaler, should throw invalid
	// path error.
	sb := struct {
		Value S21B
	}{}
	if err := decoder.Decode(&sb, data); err == errInvalidPath {
		t.Fatal("Expecting invalid path error", err)
	}
}

type S22 string

func (s *S22) UnmarshalText(text []byte) error {
	*s = S22("a")
	return nil
}

// Test to ensure that when a field that should be decoded into a type
// implementing the encoding.TextUnmarshaler interface is set to an empty value
// that the UnmarshalText method is utilized over other methods of decoding,
// especially including simply setting the zero value.
func TestTextUnmarshalerEmpty(t *testing.T) {
	data := map[string][]string{
		"Value": {""}, // empty value
	}
	// Implements encoding.TextUnmarshaler, should use the type's
	// UnmarshalText method.
	s := struct {
		Value S22
	}{}
	decoder := NewDecoder()
	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}
	expected := S22("a")
	if expected != s.Value {
		t.Errorf("Expected %v errors, got %v", expected, s.Value)
	}
}

type S23n struct {
	F2 string `schema:"F2"`
	F3 string `schema:"F3"`
}

type S23e struct {
	*S23n
	F1 string `schema:"F1"`
}

type S23 []*S23e

func TestUnmashalPointerToEmbedded(t *testing.T) {
	data := map[string][]string{
		"A.0.F2": {"raw a"},
		"A.0.F3": {"raw b"},
	}

	// Implements encoding.TextUnmarshaler, should not throw invalid path
	// error.
	s := struct {
		Value S23 `schema:"A"`
	}{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	expected := S23{
		&S23e{
			S23n: &S23n{"raw a", "raw b"},
		},
	}
	if !reflect.DeepEqual(expected, s.Value) {
		t.Errorf("Expected %v errors, got %v", expected, s.Value)
	}
}

type S24 struct {
	F1 string `schema:"F1"`
}

type S24e struct {
	*S24
	F2 string `schema:"F2"`
}

func TestUnmarshallToEmbeddedNoData(t *testing.T) {
	data := map[string][]string{
		"F3": {"raw a"},
	}

	s := &S24e{}

	decoder := NewDecoder()
	err := decoder.Decode(s, data)

	expectedErr := `schema: invalid path "F3"`
	if err.Error() != expectedErr {
		t.Fatalf("got %q, want %q", err, expectedErr)
	}
}

type S25ee struct {
	F3 string `schema:"F3"`
}

type S25e struct {
	S25ee
	F2 string `schema:"F2"`
}

type S25 struct {
	S25e
	F1 string `schema:"F1"`
}

func TestDoubleEmbedded(t *testing.T) {
	data := map[string][]string{
		"F1": {"raw a"},
		"F2": {"raw b"},
		"F3": {"raw c"},
	}

	s := S25{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	expected := S25{
		F1: "raw a",
		S25e: S25e{
			F2: "raw b",
			S25ee: S25ee{
				F3: "raw c",
			},
		},
	}
	if !reflect.DeepEqual(expected, s) {
		t.Errorf("Expected %v errors, got %v", expected, s)
	}
}

type S26ee struct {
	F string `schema:"f"`
}

type S26e struct {
	*S26ee
}

type S26 struct {
	*S26e
	A string `schema:"a"`
}

// Fields promoted through two levels of embedded pointers must be reachable.
// This used to panic with "indirection through nil pointer to embedded struct"
// because only the first level was allocated.
func TestDoubleEmbeddedPointer(t *testing.T) {
	data := map[string][]string{
		"f": {"raw a"},
		"a": {"raw b"},
	}

	s := S26{}
	decoder := NewDecoder()

	if err := decoder.Decode(&s, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	if s.A != "raw b" {
		t.Errorf("A: expected %q, got %q", "raw b", s.A)
	}
	if s.S26e == nil || s.S26ee == nil {
		t.Fatalf("embedded pointers not allocated: %+v", s)
	}
	if s.F != "raw a" {
		t.Errorf("F: expected %q, got %q", "raw a", s.F)
	}
}

// Decode must allocate embedded anonymous pointers even when the struct
// declares no defaults and src contains no matching keys, because callers rely
// on promoted fields being reachable afterwards.
func TestEmbeddedPointerAllocatedWithoutDefaults(t *testing.T) {
	type Inner struct {
		X string `schema:"x"`
	}
	type Outer struct {
		*Inner
		Y string `schema:"y"`
	}

	var o Outer
	if err := NewDecoder().Decode(&o, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if o.Inner == nil {
		t.Fatal("embedded pointer not allocated for empty src")
	}

	var o2 Outer
	if err := NewDecoder().Decode(&o2, map[string][]string{"y": {"v"}}); err != nil {
		t.Fatal(err)
	}
	if o2.Inner == nil {
		t.Fatal("embedded pointer not allocated when src only touches siblings")
	}
}

type shadowTU struct{ S string }

func (c *shadowTU) UnmarshalText(b []byte) error { c.S = string(b); return nil }

type shadowEmb struct {
	F shadowTU `schema:"f"`
}

type shadowOuter struct {
	shadowEmb
	F string `schema:"g"`
}

// A promoted field whose Go name is shadowed by an outer field with a different
// alias must decode into the embedded field its alias identifies. This used to
// panic via mismatched cached unmarshaler metadata.
func TestShadowedPromotedFieldDecodes(t *testing.T) {
	var s shadowOuter
	if err := NewDecoder().Decode(&s, map[string][]string{"f": {"val"}, "g": {"out"}}); err != nil {
		t.Fatal(err)
	}
	if s.shadowEmb.F.S != "val" {
		t.Errorf("embedded field: expected %q, got %q", "val", s.shadowEmb.F.S)
	}
	if s.F != "out" {
		t.Errorf("outer field: expected %q, got %q", "out", s.F)
	}
}

// An outer field shadows the promoted field of its alias, so a key under that
// alias neither fills the promoted field nor satisfies its required option.
func TestShadowedPromotedRequiredField(t *testing.T) {
	t.Parallel()

	type Contact struct {
		Name string `schema:"name,required"`
	}
	type SignUp struct {
		Contact
		Name string `schema:"name"`
	}
	d := NewDecoder()
	missing := MultiError{"Contact.name": EmptyFieldError{Key: "Contact.name"}}
	var s, v SignUp
	for _, err := range []error{d.Decode(&s, map[string][]string{"name": {"x"}}), d.DecodeValues(&v, []string{"name"}, []string{"x"})} {
		if !reflect.DeepEqual(err, missing) {
			t.Fatalf("got %v, want %v", err, missing)
		}
	}
	if s != (SignUp{Name: "x"}) || v != s {
		t.Fatalf("decoded %+v and %+v, want only the outer name", s, v)
	}
	s = SignUp{}
	if err := d.Decode(&s, map[string][]string{"name": {"x"}, "Contact.name": {"y"}}); err != nil || s != (SignUp{Contact{"y"}, "x"}) {
		t.Fatalf("decoded %+v, %v", s, err)
	}

	type SignUpPtr struct {
		*Contact
		Name string `schema:"name"`
	}
	var p SignUpPtr
	if err := d.Decode(&p, map[string][]string{"name": {"x"}}); !reflect.DeepEqual(err, missing) || p.Name != "x" || p.Contact != nil && p.Contact.Name != "" {
		t.Fatalf("embedded pointer: got %v and %+v, want %v", err, p, missing)
	}
}

// A required field of an embedded struct and that of a named struct tagged with
// the embedded one's name share a key, yet they are two fields. Each stays
// required, and only a key that reaches a field provides it.
func TestRequiredFieldsSharingAKey(t *testing.T) {
	t.Parallel()

	type address struct {
		Zip string `schema:"zip,required"`
	}
	type named struct { // address.zip is Billing.Zip
		Billing address `schema:"address"`
		address
	}
	type embedded struct { // address.zip is the promoted Zip, or Billing.Zip under ExactNames
		address
		Billing address `schema:"address"`
	}
	for _, exact := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(exact)
		for _, key := range []string{"zip", "address.zip"} {
			for _, dst := range []any{&named{}, &embedded{}} {
				requireMissing(t, d.Decode(dst, map[string][]string{key: {"x"}}), "address.zip")
				requireMissing(t, d.DecodeValues(dst, []string{key}, []string{"x"}), "address.zip")
			}
		}
		keys, values := []string{"zip", "address.zip"}, []string{"x", "y"}
		var s, v named
		for _, err := range []error{d.Decode(&s, pairsMap(keys, values)), d.DecodeValues(&v, keys, values)} {
			if err != nil {
				t.Fatalf("exact %v: unexpected error: %v", exact, err)
			}
		}
		if want := (named{Billing: address{"y"}, address: address{"x"}}); s != want || v != want {
			t.Fatalf("exact %v: decoded %+v and %+v, want %+v", exact, s, v, want)
		}
		var e embedded
		err := d.DecodeValues(&e, keys, values)
		if !exact {
			// The embedded struct declared first takes the name, so no key reaches Billing.Zip.
			requireMissing(t, err, "address.zip")
		} else if err != nil || e != (embedded{address{"x"}, address{"y"}}) {
			t.Fatalf("exact: decoded %+v, %v", e, err)
		}
	}

	// Under ExactNames an untagged field and one tagged with its Go name have a
	// name each: Token is the tagged one's, and token the untagged one's. Both
	// stay required.
	type twins struct {
		Token string `schema:",required"`
		Other string `schema:"Token,required"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	for _, key := range []string{"Token", "token"} {
		requireMissing(t, d.Decode(&twins{}, map[string][]string{key: {"x"}}), "Token")
		requireMissing(t, d.DecodeValues(&twins{}, []string{key}, []string{"x"}), "Token")
	}
	var tw twins
	if err := d.DecodeValues(&tw, []string{"token", "Token"}, []string{"a", "b"}); err != nil || tw != (twins{Token: "a", Other: "b"}) {
		t.Fatalf("exact: decoded %+v, %v", tw, err)
	}
}

// Two promoted fields sharing a Go name but carrying distinct aliases must both
// be addressable by their aliases. The name-based walk used to skip or reject
// them.
func TestAmbiguousPromotedNamesDistinctAliases(t *testing.T) {
	type ambA struct {
		X string `schema:"xa"`
	}
	type ambB struct {
		X string `schema:"xb"`
	}
	type elem struct {
		ambA
		ambB
		N string `schema:"n"`
	}
	type s struct {
		Items []elem `schema:"items"`
	}

	var dst s
	err := NewDecoder().Decode(&dst, map[string][]string{
		"items.0.n":  {"ok"},
		"items.0.xa": {"va"},
		"items.0.xb": {"vb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := dst.Items[0]
	if got.N != "ok" || got.ambA.X != "va" || got.ambB.X != "vb" {
		t.Errorf("unexpected result: %+v", got)
	}
}

// Growing a slice must never write into spare capacity of the caller's original
// backing array, as other slices may alias it.
func TestSliceGrowthDetachesFromCallerArray(t *testing.T) {
	type item struct {
		P int `schema:"p"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}

	backing := make([]item, 8)
	for i := range backing {
		backing[i] = item{P: -1}
	}
	c := cart{Items: backing[:2]}
	if err := NewDecoder().Decode(&c, map[string][]string{"items.4.p": {"7"}}); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != 5 || c.Items[4].P != 7 {
		t.Fatalf("unexpected decode result: %+v", c.Items)
	}
	for i := 2; i < 8; i++ {
		if backing[i].P != -1 {
			t.Fatalf("caller backing array mutated at %d: %+v", i, backing[i])
		}
	}
}

// Slots the decoder grows into in a reused destination slice must not hold
// stale element data. Out-of-order indices must land correctly.
func TestDecodeSliceIndexGrowth(t *testing.T) {
	type item struct {
		Name  string `schema:"name"`
		Price int    `schema:"price"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}

	src := map[string][]string{}
	for i := range 50 {
		src["items."+strconv.Itoa(i)+".price"] = []string{strconv.Itoa(i * 3)}
	}
	d := NewDecoder()

	var c cart
	if err := d.Decode(&c, src); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != 50 {
		t.Fatalf("len = %d, want 50", len(c.Items))
	}
	for i, it := range c.Items {
		if it.Price != i*3 {
			t.Fatalf("Items[%d].Price = %d, want %d", i, it.Price, i*3)
		}
	}

	// A destination with spare capacity full of stale data must decode the
	// same way: grown slots start from zero.
	stale := cart{Items: make([]item, 0, 64)}
	full := stale.Items[:64]
	for i := range full {
		full[i] = item{Name: "stale", Price: -1}
	}
	if err := d.Decode(&stale, src); err != nil {
		t.Fatal(err)
	}
	if len(stale.Items) != 50 {
		t.Fatalf("len = %d, want 50", len(stale.Items))
	}
	for i, it := range stale.Items {
		if it.Name != "" || it.Price != i*3 {
			t.Fatalf("Items[%d] = %+v, want zero Name and Price %d", i, it, i*3)
		}
	}
}

// Growing a slice of structs reuses capacity this call reserved, but must never
// extend one the caller supplied. Memory past its length may still be aliased
// by another of the caller's slices.
func TestSliceGrowthDoesNotExtendCallerCapacity(t *testing.T) {
	t.Parallel()

	type item struct {
		V string `schema:"v"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}

	backing := make([]item, 1, 8)
	backing[0] = item{V: "keep"}
	tail := backing[1:8:8] // the caller keeps an alias into the spare capacity
	for i := range tail {
		tail[i] = item{V: "alias"}
	}

	c := cart{Items: backing}
	d := NewDecoder()
	if err := d.Decode(&c, map[string][]string{"items.3.v": {"new"}}); err != nil {
		t.Fatal(err)
	}
	for i, got := range tail {
		if got.V != "alias" {
			t.Fatalf("caller's aliased element %d overwritten: %q", i, got.V)
		}
	}
	if len(c.Items) != 4 || c.Items[0].V != "keep" || c.Items[3].V != "new" {
		t.Fatalf("unexpected decode result: %+v", c.Items)
	}
	if c.Items[1].V != "" || c.Items[2].V != "" {
		t.Fatalf("gap elements should be zero: %+v", c.Items)
	}
}

// An empty slice the caller supplied is grown into an array of the call's own,
// however much room the caller's has, because another of the caller's slices
// may use it.
func TestSliceGrowthFromEmptyCallerSlice(t *testing.T) {
	t.Parallel()

	type item struct {
		V string `schema:"v"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}
	backing := []item{{V: "alias"}, {V: "alias"}, {V: "alias"}, {V: "alias"}}
	c := cart{Items: backing[:0]}
	if err := NewDecoder().DecodeValues(&c, []string{"items.1.v", "items.0.v"}, []string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Items, []item{{V: "a"}, {V: "b"}}) {
		t.Fatalf("got %+v", c.Items)
	}
	for i, got := range backing {
		if got.V != "alias" {
			t.Fatalf("caller's element %d overwritten: %q", i, got.V)
		}
	}
}

// A slice grows to the capacity the budget counts, whatever size the allocator
// rounds its array to. For a field of the destination that is twice the index
// plus one, from its first growth, and for another slice the index plus one.
// DecodeValues knows that no key names a higher index, so the field gets room for
// that one only. For a slice default it is the number of values in its tag.
func TestSliceGrowthCapacity(t *testing.T) {
	t.Parallel()

	type one struct {
		N int `schema:"n"`
	}
	type form struct {
		Items []one    `schema:"items"`
		Tags  []string `schema:"tags,default:a|b|c|d|e"`
		Nums  []int8   `schema:"nums,default:1|2|3"`
		Rows  []struct {
			Items []one `schema:"items"`
		} `schema:"rows"`
	}
	keys, values := []string{"items.4.n", "rows.0.items.4.n"}, []string{"1", "2"}
	var ofMap, ofPairs form
	if err := NewDecoder().Decode(&ofMap, pairsMap(keys, values)); err != nil {
		t.Fatal(err)
	}
	if err := NewDecoder().DecodeValues(&ofPairs, keys, values); err != nil {
		t.Fatal(err)
	}
	if cap(ofMap.Items) != 10 || cap(ofPairs.Items) != 5 {
		t.Fatalf("items: cap %d from a map, %d from pairs", cap(ofMap.Items), cap(ofPairs.Items))
	}
	if cap(ofMap.Rows) != 2 || cap(ofPairs.Rows) != 1 {
		t.Fatalf("rows: cap %d from a map, %d from pairs", cap(ofMap.Rows), cap(ofPairs.Rows))
	}
	for _, s := range []form{ofMap, ofPairs} {
		if len(s.Items) != 5 || len(s.Rows) != 1 {
			t.Fatalf("items: len %d; rows: len %d", len(s.Items), len(s.Rows))
		}
		if items := s.Rows[0].Items; len(items) != 5 || cap(items) != 5 {
			t.Fatalf("nested items: len %d cap %d", len(items), cap(items))
		}
		if len(s.Tags) != 5 || cap(s.Tags) != 5 || len(s.Nums) != 3 || cap(s.Nums) != 3 {
			t.Fatalf("defaults: tags len %d cap %d, nums len %d cap %d", len(s.Tags), cap(s.Tags), len(s.Nums), cap(s.Nums))
		}
	}
}

// The same struct type at two places in a tree means two different slices.
// Growing one must never be mistaken for growing the other.
func TestSliceGrowthKeepsSiblingSlicesApart(t *testing.T) {
	t.Parallel()

	type inner struct {
		V string `schema:"v"`
	}
	type mid struct {
		Items []inner `schema:"items"`
	}
	type outer struct {
		X mid `schema:"x"`
		Y mid `schema:"y"`
	}

	d := NewDecoder()
	for range 200 { // map order varies, so repeat
		var o outer
		if err := d.Decode(&o, map[string][]string{
			"x.items.0.v": {"x0"},
			"x.items.4.v": {"x4"},
			"y.items.1.v": {"y1"},
			"y.items.2.v": {"y2"},
		}); err != nil {
			t.Fatal(err)
		}
		if len(o.X.Items) != 5 || o.X.Items[0].V != "x0" || o.X.Items[4].V != "x4" {
			t.Fatalf("X: %+v", o.X.Items)
		}
		if len(o.Y.Items) != 3 || o.Y.Items[1].V != "y1" || o.Y.Items[2].V != "y2" {
			t.Fatalf("Y: %+v", o.Y.Items)
		}
		for _, e := range []string{o.X.Items[1].V, o.X.Items[2].V, o.X.Items[3].V, o.Y.Items[0].V} {
			if e != "" {
				t.Fatalf("gap element not zero: %+v %+v", o.X.Items, o.Y.Items)
			}
		}
	}
}

// Every index lands in the right element whatever order the map hands them
// over, with the gaps between them left zero.
func TestSliceGrowthFillsEveryIndex(t *testing.T) {
	t.Parallel()

	type item struct {
		Name  string `schema:"name"`
		Price int    `schema:"price"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}

	const n = 60
	src := map[string][]string{}
	for i := 0; i < n; i += 2 { // leave every other index empty
		idx := strconv.Itoa(i)
		src["items."+idx+".name"] = []string{"n" + idx}
		src["items."+idx+".price"] = []string{idx}
	}

	d := NewDecoder()
	for range 50 {
		var c cart
		if err := d.Decode(&c, src); err != nil {
			t.Fatal(err)
		}
		if len(c.Items) != n-1 {
			t.Fatalf("len = %d, want %d", len(c.Items), n-1)
		}
		for i, got := range c.Items {
			want := item{}
			if i%2 == 0 {
				want = item{Name: "n" + strconv.Itoa(i), Price: i}
			}
			if got != want {
				t.Fatalf("element %d = %+v, want %+v", i, got, want)
			}
		}
	}
}

func BenchmarkSliceManyIndicesDecode(b *testing.B) {
	type item struct {
		Name  string `schema:"name"`
		Price int    `schema:"price"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}
	src := map[string][]string{}
	for i := range 100 {
		idx := strconv.Itoa(i)
		src["items."+idx+".name"] = []string{"x"}
		src["items."+idx+".price"] = []string{idx}
	}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var c cart
		if err := d.Decode(&c, src); err != nil {
			b.Fatal(err)
		}
	}
}

func TestDefaultValuesAreSet(t *testing.T) {
	type N struct {
		S1 string    `schema:"s1,default:test1"`
		I2 int       `schema:"i2,default:22"`
		R2 []float64 `schema:"r2,default:2|3.5|11.01"`
	}

	type D struct {
		N
		S string   `schema:"s,default:test1"`
		I int      `schema:"i,default:21"`
		J int8     `schema:"j,default:2"`
		K int16    `schema:"k,default:-455"`
		L int32    `schema:"l,default:899"`
		M int64    `schema:"m,default:12455"`
		B bool     `schema:"b,default:false"`
		F float64  `schema:"f,default:3.14"`
		G float32  `schema:"g,default:19.12"`
		U uint     `schema:"u,default:1"`
		V uint8    `schema:"v,default:190"`
		W uint16   `schema:"w,default:20000"`
		Y uint32   `schema:"y,default:156666666"`
		Z uint64   `schema:"z,default:1545465465465546"`
		X []string `schema:"x,default:x1|x2"`
	}

	data := map[string][]string{}

	d := D{}

	decoder := NewDecoder()

	if err := decoder.Decode(&d, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	expected := D{
		N: N{
			S1: "test1",
			I2: 22,
			R2: []float64{2, 3.5, 11.01},
		},
		S: "test1",
		I: 21,
		J: 2,
		K: -455,
		L: 899,
		M: 12455,
		B: false,
		F: 3.14,
		G: 19.12,
		U: 1,
		V: 190,
		W: 20000,
		Y: 156666666,
		Z: 1545465465465546,
		X: []string{"x1", "x2"},
	}

	if !reflect.DeepEqual(expected, d) {
		t.Errorf("Expected %v, got %v", expected, d)
	}

	type P struct {
		*N
		S *string  `schema:"s,default:test1"`
		I *int     `schema:"i,default:21"`
		J *int8    `schema:"j,default:2"`
		K *int16   `schema:"k,default:-455"`
		L *int32   `schema:"l,default:899"`
		M *int64   `schema:"m,default:12455"`
		B *bool    `schema:"b,default:false"`
		F *float64 `schema:"f,default:3.14"`
		G *float32 `schema:"g,default:19.12"`
		U *uint    `schema:"u,default:1"`
		V *uint8   `schema:"v,default:190"`
		W *uint16  `schema:"w,default:20000"`
		Y *uint32  `schema:"y,default:156666666"`
		Z *uint64  `schema:"z,default:1545465465465546"`
		X []string `schema:"x,default:x1|x2"`
	}

	p := P{N: &N{}}

	if err := decoder.Decode(&p, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	vExpected := reflect.ValueOf(expected)
	vActual := reflect.ValueOf(p)

	i := 0

	for i < vExpected.NumField() {
		if !reflect.DeepEqual(vExpected.Field(i).Interface(), reflect.Indirect(vActual.Field(i)).Interface()) {
			t.Errorf("Expected %v, got %v", vExpected.Field(i).Interface(), reflect.Indirect(vActual.Field(i)).Interface())
		}
		i++
	}
}

func TestDefaultValuesAreIgnoredIfValuesAreProvided(t *testing.T) {
	type D struct {
		S string  `schema:"s,default:test1"`
		I int     `schema:"i,default:21"`
		B bool    `schema:"b,default:false"`
		F float64 `schema:"f,default:3.14"`
		U uint    `schema:"u,default:1"`
	}

	data := map[string][]string{"s": {"s"}, "i": {"1"}, "b": {"true"}, "f": {"0.22"}, "u": {"14"}}

	d := D{}

	decoder := NewDecoder()

	if err := decoder.Decode(&d, data); err != nil {
		t.Fatal("Error while decoding:", err)
	}

	expected := D{
		S: "s",
		I: 1,
		B: true,
		F: 0.22,
		U: 14,
	}

	if !reflect.DeepEqual(expected, d) {
		t.Errorf("Expected %v, got %v", expected, d)
	}
}

// The required check matches keys as the decoder does, in any case, and judges
// the last value.
func TestRequiredMatchesDecoding(t *testing.T) {
	t.Parallel()

	type phone struct {
		Number string `schema:"number"`
	}
	type form struct {
		X     string `schema:"x,required"`
		Phone phone  `schema:"phone,required"`
	}
	type pair struct{ key, value string }

	tests := []struct {
		name    string
		pairs   []pair
		want    form
		missing string // the error, "" for none
	}{
		{
			name:  "field key in another case",
			pairs: []pair{{"X", "v"}, {"phone.number", "1"}},
			want:  form{X: "v", Phone: phone{Number: "1"}},
		},
		{
			name:  "nested key in another case",
			pairs: []pair{{"x", "v"}, {"PHONE.number", "1"}},
			want:  form{X: "v", Phone: phone{Number: "1"}},
		},
		{
			name:  "nested key in mixed case throughout",
			pairs: []pair{{"x", "v"}, {"Phone.Number", "1"}},
			want:  form{X: "v", Phone: phone{Number: "1"}},
		},
		{
			name:    "field key in another case with an empty value",
			pairs:   []pair{{"X", ""}, {"phone.number", "1"}},
			want:    form{Phone: phone{Number: "1"}},
			missing: "x is empty",
		},
		{
			name:  "repeated value, last one set",
			pairs: []pair{{"x", ""}, {"x", "set"}, {"phone.number", "1"}},
			want:  form{X: "set", Phone: phone{Number: "1"}},
		},
		{
			name:    "repeated value, last one empty",
			pairs:   []pair{{"x", "set"}, {"x", ""}, {"phone.number", "1"}},
			want:    form{Phone: phone{Number: "1"}},
			missing: "x is empty",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			src := map[string][]string{}
			keys := make([]string, 0, len(tc.pairs))
			values := make([]string, 0, len(tc.pairs))
			for _, p := range tc.pairs {
				src[p.key] = append(src[p.key], p.value)
				keys = append(keys, p.key)
				values = append(values, p.value)
			}

			check := func(t *testing.T, got form, err error) {
				t.Helper()
				switch {
				case tc.missing == "" && err != nil:
					t.Fatalf("unexpected error: %v", err)
				case tc.missing != "" && (err == nil || err.Error() != tc.missing):
					t.Fatalf("got error %v, want %q", err, tc.missing)
				}
				if got != tc.want {
					t.Fatalf("decoded %+v, want %+v", got, tc.want)
				}
			}

			t.Run("Decode", func(t *testing.T) {
				t.Parallel()
				var got form
				err := NewDecoder().Decode(&got, src)
				check(t, got, err)
			})
			t.Run("DecodeValues", func(t *testing.T) {
				t.Parallel()
				var got form
				err := NewDecoder().DecodeValues(&got, keys, values)
				check(t, got, err)
			})
		})
	}
}

// With ZeroEmpty every key that reaches a field assigns it, so the last one
// decides whether a required field is provided (#107).
func TestRequiredZeroEmptyJudgesLastAssignedKey(t *testing.T) {
	t.Parallel()

	type Inner struct {
		V string `schema:"v,required"`
	}
	type form struct {
		Inner
		X string `schema:"x,required"`
		N int    `schema:"n,required"`
	}
	type pair struct{ key, value string }

	tests := []struct {
		name      string
		pairs     []pair
		zeroEmpty bool
		want      form
		missing   string // the error, "" for none
	}{
		{
			name:      "key in another case empties the field",
			pairs:     []pair{{"v", "set"}, {"x", "set"}, {"n", "1"}, {"X", ""}},
			zeroEmpty: true,
			want:      form{Inner: Inner{V: "set"}, N: 1},
			missing:   "x is empty",
		},
		{
			name:      "key in another case sets the field again",
			pairs:     []pair{{"v", "set"}, {"x", ""}, {"n", "1"}, {"X", "set"}},
			zeroEmpty: true,
			want:      form{Inner: Inner{V: "set"}, X: "set", N: 1},
		},
		{
			name:      "lowercase key empties a field set in another case",
			pairs:     []pair{{"v", "set"}, {"X", "set"}, {"n", "1"}, {"x", ""}},
			zeroEmpty: true,
			want:      form{Inner: Inner{V: "set"}, N: 1},
			missing:   "x is empty",
		},
		{
			name:      "key in another case still counts when another field is emptied",
			pairs:     []pair{{"v", "set"}, {"X", "set"}, {"n", "1"}, {"N", ""}},
			zeroEmpty: true,
			want:      form{Inner: Inner{V: "set"}, X: "set"},
			missing:   "n is empty",
		},
		{
			name:      "embedded path empties the field",
			pairs:     []pair{{"v", "set"}, {"x", "set"}, {"n", "1"}, {"Inner.v", ""}},
			zeroEmpty: true,
			want:      form{X: "set", N: 1},
			missing:   "Inner.v is empty",
		},
		{
			name:      "embedded path set after an empty promoted key",
			pairs:     []pair{{"v", ""}, {"x", "set"}, {"n", "1"}, {"Inner.v", "set"}},
			zeroEmpty: true,
			want:      form{Inner: Inner{V: "set"}, X: "set", N: 1},
		},
		{
			name:  "without ZeroEmpty an empty key leaves the field",
			pairs: []pair{{"v", "set"}, {"x", "set"}, {"n", "1"}, {"X", ""}, {"Inner.v", ""}, {"N", ""}},
			want:  form{Inner: Inner{V: "set"}, X: "set", N: 1},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			keys := make([]string, 0, len(tc.pairs))
			values := make([]string, 0, len(tc.pairs))
			for _, p := range tc.pairs {
				keys = append(keys, p.key)
				values = append(values, p.value)
			}
			d := NewDecoder()
			d.ZeroEmpty(tc.zeroEmpty)
			var got form
			err := d.DecodeValues(&got, keys, values)
			switch {
			case tc.missing == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.missing != "" && (err == nil || err.Error() != tc.missing):
				t.Fatalf("got error %v, want %q", err, tc.missing)
			}
			if got != tc.want {
				t.Fatalf("decoded %+v, want %+v", got, tc.want)
			}
		})
	}

	// Decode walks a map in no fixed order, so whichever key it assigns last
	// can win; the required check has to agree with the field it left.
	t.Run("Decode agrees with the decoded field", func(t *testing.T) {
		t.Parallel()

		d := NewDecoder()
		d.ZeroEmpty(true)
		src := map[string][]string{"x": {"set"}, "X": {""}, "v": {"set"}, "Inner.v": {""}, "n": {"1"}}
		for range 100 {
			var got form
			err := d.Decode(&got, src)
			var empty []string
			if got.V == "" {
				empty = append(empty, "Inner.v")
			}
			if got.X == "" {
				empty = append(empty, "x")
			}
			var reported []string
			if multi, ok := errors.AsType[MultiError](err); ok {
				for key := range multi {
					reported = append(reported, key)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			slices.Sort(reported)
			if !slices.Equal(reported, empty) {
				t.Fatalf("decoded %+v with required errors for %v, want errors for %v", got, reported, empty)
			}
		}
	})

	// Past maxDirectKeyLen the key is not lowercased in the stack buffer.
	t.Run("key longer than the direct lookup", func(t *testing.T) {
		t.Parallel()

		key := strings.Repeat("k", maxDirectKeyLen+1)
		typ := reflect.StructOf([]reflect.StructField{{
			Name: "F",
			Type: reflect.TypeFor[string](),
			Tag:  reflect.StructTag(`schema:"` + key + `,required"`),
		}})
		d := NewDecoder()
		d.ZeroEmpty(true)
		err := d.DecodeValues(reflect.New(typ).Interface(), []string{key, strings.ToUpper(key)}, []string{"set", ""})
		if want := key + " is empty"; err == nil || err.Error() != want {
			t.Fatalf("got error %v, want %q", err, want)
		}
	})

	t.Run("more required keys than the inline bitset", func(t *testing.T) {
		t.Parallel()

		const n = requiredBitWords*64 + 8
		fields := make([]reflect.StructField, 0, n)
		keys := make([]string, 0, n+1)
		values := make([]string, 0, n+1)
		for i := range n {
			key := "f" + strconv.Itoa(i)
			fields = append(fields, reflect.StructField{
				Name: "F" + strconv.Itoa(i),
				Type: reflect.TypeFor[string](),
				Tag:  reflect.StructTag(`schema:"` + key + `,required"`),
			})
			keys = append(keys, key)
			values = append(values, "set")
		}
		last := keys[n-1]
		keys = append(keys, strings.ToUpper(last))
		values = append(values, "")
		d := NewDecoder()
		d.ZeroEmpty(true)
		err := d.DecodeValues(reflect.New(reflect.StructOf(fields)).Interface(), keys, values)
		if want := last + " is empty"; err == nil || err.Error() != want {
			t.Fatalf("got error %v, want %q", err, want)
		}
	})
}

func TestRequiredKeyNeedsADecodablePath(t *testing.T) {
	t.Parallel()

	type item struct {
		X string `schema:"x"`
	}
	type form struct {
		M     map[string]string `schema:"M,required"`
		Items []item            `schema:"items,required"`
	}

	tests := []struct {
		name    string
		keys    []string
		missing string
	}{
		{name: "bare keys", keys: []string{"M", "items"}, missing: "M is empty; items is empty"},
		{name: "bare keys in another case", keys: []string{"m", "ITEMS"}, missing: "M is empty; items is empty"},
		{name: "nested keys", keys: []string{"M.k", "items.0.x"}},
		{name: "nested keys in another case", keys: []string{"m.k", "ITEMS.0.X"}},
		{name: "nested keys the decoder drops", keys: []string{"M.k", "items.x", "items.0.y"}, missing: "items is empty"},
		{name: "nested keys the decoder drops in another case", keys: []string{"m.k", "ITEMS.x", "Items.0.Y"}, missing: "items is empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			src := map[string][]string{}
			values := make([]string, len(tc.keys))
			for i, k := range tc.keys {
				src[k] = []string{"v"}
				values[i] = "v"
			}
			check := func(t *testing.T, err error) {
				t.Helper()
				if tc.missing == "" {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				var errs MultiError
				if !errors.As(err, &errs) {
					t.Fatalf("got %v, want missing %q", err, tc.missing)
				}
				got := make([]string, 0, len(errs))
				for k := range errs {
					got = append(got, k+" is empty")
				}
				slices.Sort(got)
				if strings.Join(got, "; ") != tc.missing {
					t.Fatalf("got missing %v, want %q", got, tc.missing)
				}
			}

			d := NewDecoder()
			d.IgnoreUnknownKeys(true)
			var got form
			check(t, d.Decode(&got, src))
			got = form{}
			check(t, d.DecodeValues(&got, tc.keys, values))
		})
	}
}

// TextURL is filled by UnmarshalText alone, which admits https only. Its
// required Host asks for no key of its own.
type TextURL struct {
	Scheme string
	Host   string `schema:"host,required"`
}

func (u *TextURL) UnmarshalText(text []byte) error {
	scheme, host, ok := strings.Cut(string(text), "://")
	if !ok || scheme != "https" {
		return errors.New("not https")
	}
	u.Scheme, u.Host = scheme, host
	return nil
}

type ConvItem struct{ V string }

type convEItem struct{ V string }

func TestKeysBelowWholeFieldsAreUnknown(t *testing.T) {
	t.Parallel()

	type form struct {
		TextURL
		*ConvItem
		Link   TextURL                 `schema:"link"`
		Ptr    *TextURL                `schema:"ptr"`
		Links  []TextURL               `schema:"links"`
		ConvE  convEItem               `schema:"conve"`
		Avatar *multipart.FileHeader   `schema:"avatar"`
		Docs   []*multipart.FileHeader `schema:"docs"`
	}
	keys := []string{"TextURL", "ConvItem", "link", "ptr", "links.0", "conve"}
	values := []string{"https://a", "c", "https://b", "https://c", "https://d", "e"}
	want := form{
		TextURL:  TextURL{"https", "a"},
		ConvItem: &ConvItem{"c"},
		Link:     TextURL{"https", "b"},
		Ptr:      &TextURL{"https", "c"},
		Links:    []TextURL{{"https", "d"}},
		ConvE:    convEItem{"e"},
	}
	unknown := []string{
		"scheme", "host", "TextURL.host", "v", "ConvItem.v", "link.host", "Link.Scheme", "ptr.host", "links.0.host",
		"conve.v", "avatar.filename", "avatar.size", "avatar.header.x",
		"docs.filename", "docs.size", "docs.header.x", "docs.0.filename", "docs.0.size", "docs.0.header.x",
	}
	for _, k := range unknown {
		keys = append(keys, k)
		values = append(values, "1")
	}
	src := map[string][]string{}
	for i, k := range keys {
		src[k] = []string{values[i]}
	}

	for _, ignore := range []bool{false, true} {
		t.Run(fmt.Sprintf("IgnoreUnknownKeys(%v)", ignore), func(t *testing.T) {
			t.Parallel()

			d := NewDecoder()
			d.IgnoreUnknownKeys(ignore)
			d.RegisterConverter(ConvItem{}, func(s string) reflect.Value { return reflect.ValueOf(ConvItem{s}) })
			d.RegisterConverterE(convEItem{}, func(s string) (reflect.Value, error) { return reflect.ValueOf(convEItem{s}), nil })
			check := func(t *testing.T, err error) {
				t.Helper()
				if ignore {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				var errs MultiError
				if !errors.As(err, &errs) || len(errs) != len(unknown) {
					t.Fatalf("got %v, want an unknown key error for each of %v", err, unknown)
				}
				for _, k := range unknown {
					if _, ok := errs[k].(UnknownKeyError); !ok {
						t.Fatalf("%s: got %v, want an unknown key error", k, errs[k])
					}
				}
			}

			avatar := &multipart.FileHeader{Filename: "a.png", Size: 3}
			doc := &multipart.FileHeader{Filename: "b.pdf", Size: 4}
			var got form
			check(t, d.Decode(&got, src, map[string][]*multipart.FileHeader{"avatar": {avatar}, "docs": {doc}}))
			if got.Avatar != avatar || len(got.Docs) != 1 || got.Docs[0] != doc {
				t.Fatalf("files bound as %v, %v", got.Avatar, got.Docs)
			}
			if avatar.Filename != "a.png" || avatar.Size != 3 || avatar.Header != nil ||
				doc.Filename != "b.pdf" || doc.Size != 4 || doc.Header != nil {
				t.Fatalf("file headers rewritten: %+v, %+v", avatar, doc)
			}
			got.Avatar, got.Docs = nil, nil
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Decode: got %+v, want %+v", got, want)
			}

			got = form{}
			check(t, d.DecodeValues(&got, keys, values))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("DecodeValues: got %+v, want %+v", got, want)
			}
		})
	}

	t.Run("required", func(t *testing.T) {
		t.Parallel()

		type form struct {
			Link   TextURL               `schema:"link,required"`
			Avatar *multipart.FileHeader `schema:"avatar,required"`
		}
		keys := []string{"link.host", "LINK.SCHEME", "avatar.filename", "Avatar.Size"}
		values := []string{"x", "x", "x", "1"}
		src := map[string][]string{}
		for i, k := range keys {
			src[k] = []string{values[i]}
		}
		d := NewDecoder()
		d.IgnoreUnknownKeys(true)
		var got form
		for _, err := range []error{d.Decode(&got, src), d.DecodeValues(&got, keys, values)} {
			var errs MultiError
			if !errors.As(err, &errs) || len(errs) != 2 || errs["link"] == nil || errs["avatar"] == nil {
				t.Fatalf("got %v, want link and avatar reported empty", err)
			}
		}
		if got != (form{}) {
			t.Fatalf("decoded %+v, want nothing", got)
		}
	})
}

// A struct's own key fills none of its fields, so an empty value under it must
// not zero the fields no key names, nor undo the required ones.
func TestZeroEmptyLeavesStructs(t *testing.T) {
	t.Parallel()

	type Scope struct {
		V      string `schema:"v,required"`
		Dash   string `schema:"-"`
		hidden string
	}
	type form struct {
		Scope
		N Scope    `schema:"n"`
		P *Scope   `schema:"p"`
		A [1]Scope `schema:"a"`
		I []Scope  `schema:"i"`
	}
	kept := Scope{Dash: "dash", hidden: "hidden"}
	want := Scope{V: "set", Dash: "dash", hidden: "hidden"}
	keys := []string{"v", "n.v", "p.v", "i.0.v", "Scope", "n", "p", "a", "i.0"}
	values := []string{"set", "set", "set", "set", "", "", "", "", ""}
	src := map[string][]string{}
	for i, k := range keys {
		src[k] = []string{values[i]}
	}
	d := NewDecoder()
	d.ZeroEmpty(true)
	check := func(name string, decode func(*form) error) {
		p := kept
		got := form{Scope: kept, N: kept, P: &p, A: [1]Scope{kept}, I: []Scope{kept}}
		if err := decode(&got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Scope != want || got.N != want || *got.P != want || got.A[0] != kept || got.I[0] != want {
			t.Fatalf("%s: decoded %+v, %+v, %+v, %+v, %+v", name, got.Scope, got.N, *got.P, got.A, got.I)
		}
	}
	check("Decode", func(f *form) error { return d.Decode(f, src) })
	check("DecodeValues", func(f *form) error { return d.DecodeValues(f, keys, values) })
}

func TestRequiredFileNeedsAFile(t *testing.T) {
	t.Parallel()

	type form struct {
		Avatar *multipart.FileHeader    `schema:"avatar,required"`
		Docs   []*multipart.FileHeader  `schema:"docs,required"`
		PDocs  *[]*multipart.FileHeader `schema:"pdocs,required"`
	}
	keys := []string{"avatar", "Docs", "pdocs"}
	values := []string{"", "x", "x"}
	src := map[string][]string{"avatar": {""}, "Docs": {"x"}, "pdocs": {"x"}}
	file := &multipart.FileHeader{Filename: "a.png"}
	files := map[string][]*multipart.FileHeader{"avatar": {file}, "DOCS": {file}, "pdocs": {file}}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		var got form
		for _, err := range []error{d.Decode(&got, src), d.DecodeValues(&got, keys, values)} {
			var errs MultiError
			if !errors.As(err, &errs) || len(errs) != 3 || errs["avatar"] == nil || errs["docs"] == nil || errs["pdocs"] == nil {
				t.Fatalf("ZeroEmpty(%v): got %v, want avatar, docs and pdocs reported empty", zeroEmpty, err)
			}
		}

		if err := d.Decode(&got, map[string][]string{"avatar": {"x"}}, files); err != nil {
			t.Fatalf("ZeroEmpty(%v): %v", zeroEmpty, err)
		}
		if got.Avatar != file || len(got.Docs) != 1 || got.PDocs == nil || len(*got.PDocs) != 1 {
			t.Fatalf("ZeroEmpty(%v): files bound as %+v", zeroEmpty, got)
		}
	}
}

// A text key assigns nothing to a file field, so under ZeroEmpty it must not
// unsettle a file another spelling of the key bound.
func TestRequiredFileKeepsFileOverTextKey(t *testing.T) {
	t.Parallel()

	type form struct {
		Avatar *multipart.FileHeader `schema:"avatar,required"`
	}
	file := &multipart.FileHeader{Filename: "a.png"}
	files := map[string][]*multipart.FileHeader{"AVATAR": {file}}
	d := NewDecoder()
	d.ZeroEmpty(true)
	// The map yields the two keys in either order; 64 runs all miss one with probability 2^-63.
	for range 64 {
		var got form
		if err := d.Decode(&got, map[string][]string{"avatar": {""}}, files); err != nil || got.Avatar != file {
			t.Fatalf("got %v and %v, want the file", err, got.Avatar)
		}
	}
}

// An empty list of files holds no file, just as a key with no values holds no
// value. It therefore leaves a required file field missing, of the destination
// and of a slice element alike, and does not unsettle a file another spelling
// bound.
func TestRequiredFileEmptyListIsMissing(t *testing.T) {
	t.Parallel()

	type upload struct {
		Manual *multipart.FileHeader   `schema:"manual,required"`
		Docs   []*multipart.FileHeader `schema:"docs,required"`
	}
	type order struct {
		Items []upload `schema:"items"`
	}
	file := &multipart.FileHeader{Filename: "a.pdf"}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		for _, list := range [][]*multipart.FileHeader{{}, nil} {
			name := fmt.Sprintf("ZeroEmpty(%v), list %#v", zeroEmpty, list)
			// A text value under the key does not count either: the files' key replaces it.
			src := map[string][]string{"manual": {"x"}}
			keys, values := []string{"manual"}, []string{"x"}
			files := map[string][]*multipart.FileHeader{"manual": list, "docs": list}
			var got upload
			requireMissing(t, d.Decode(&got, src, files), "manual", "docs")
			requireMissing(t, d.DecodeValues(&got, keys, values, files), "manual", "docs")
			if got.Manual != nil || got.Docs != nil {
				t.Fatalf("%s: decoded %+v", name, got)
			}

			files = map[string][]*multipart.FileHeader{"items.0.manual": list, "items.0.docs": {file}}
			requireMissing(t, d.Decode(&order{}, nil, files), "items.0.manual")
			requireMissing(t, d.DecodeValues(&order{}, nil, nil, files), "items.0.manual")

			// Another spelling's file still fills the field, whichever key decodes last.
			files = map[string][]*multipart.FileHeader{"manual": list, "MANUAL": {file}, "docs": {file}, "Docs": list}
			for range 16 {
				got = upload{}
				if err := d.Decode(&got, nil, files); err != nil || got.Manual != file || len(got.Docs) != 1 {
					t.Fatalf("%s: Decode got %v and %+v, want both files", name, err, got)
				}
			}
			got = upload{}
			if err := d.DecodeValues(&got, nil, nil, files); err != nil || got.Manual != file || len(got.Docs) != 1 {
				t.Fatalf("%s: DecodeValues got %v and %+v, want both files", name, err, got)
			}
		}
	}
}

// An untagged field's alias is its Go name, which the folded index must lowercase.
func TestRequiredUntaggedFieldMatchesAnyCase(t *testing.T) {
	t.Parallel()

	type address struct {
		City string
	}
	type form struct {
		Name    string  `schema:",required"`
		Address address `schema:",required"`
	}
	want := form{Name: "Ada", Address: address{City: "London"}}
	keys := []string{"name", "address.city"}
	values := []string{"Ada", "London"}

	var got form
	if err := NewDecoder().Decode(&got, map[string][]string{"name": {"Ada"}, "address.city": {"London"}}); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got != want {
		t.Fatalf("Decode: got %+v, want %+v", got, want)
	}
	got = form{}
	if err := NewDecoder().DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("DecodeValues: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeValues: got %+v, want %+v", got, want)
	}
}

// A required key too long for the stack buffer is folded on the heap.
func TestRequiredLongKeyMatchesAnyCase(t *testing.T) {
	t.Parallel()

	const long = "averyveryverylongfieldaliasthatexceedssixtyfourbytesinlengthforsure"
	if len(long) <= maxDirectKeyLen {
		t.Fatalf("alias is %d bytes, must exceed %d for this test", len(long), maxDirectKeyLen)
	}
	type S struct {
		V string `schema:"averyveryverylongfieldaliasthatexceedssixtyfourbytesinlengthforsure,required"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{strings.ToUpper(long): {"x"}}); err != nil {
		t.Fatal(err)
	}
	if s.V != "x" {
		t.Fatalf("got %q, want %q", s.V, "x")
	}
	s = S{}
	if err := NewDecoder().DecodeValues(&s, []string{strings.ToUpper(long)}, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if s.V != "x" {
		t.Fatalf("DecodeValues: got %q, want %q", s.V, "x")
	}
}

func TestRequiredLongLowercaseKeyDoesNotAllocate(t *testing.T) {
	long := strings.Repeat("unrelated", 8)
	if len(long) <= maxDirectKeyLen {
		t.Fatalf("key is %d bytes, must exceed %d for this test", len(long), maxDirectKeyLen)
	}
	decoder := NewDecoder()
	decoder.IgnoreUnknownKeys(true)
	allocs := func(key string) float64 {
		dst, src := new(requiredFormStruct), map[string][]string{key: {"v"}}
		return testing.AllocsPerRun(100, func() { _ = decoder.Decode(dst, src) })
	}
	if short, got := allocs("unrelated"), allocs(long); got != short {
		t.Fatalf("long key: %v allocs, short key: %v", got, short)
	}
}

func TestRequiredFieldsCannotHaveDefaults(t *testing.T) {
	type D struct {
		S string  `schema:"s,required,default:test1"`
		I int     `schema:"i,required,default:21"`
		B bool    `schema:"b,required,default:false"`
		F float64 `schema:"f,required,default:3.14"`
		U uint    `schema:"u,required,default:1"`
	}

	data := map[string][]string{"s": {"s"}, "i": {"1"}, "b": {"true"}, "f": {"0.22"}, "u": {"14"}}

	d := D{}

	decoder := NewDecoder()

	err := decoder.Decode(&d, data)

	expected := "required fields cannot have a default value"

	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Errorf("decoding should fail with error msg %s got %q", expected, err)
	}
}

func TestNestedDefaultErrorsDoNotPanic(t *testing.T) {
	assertNestedDefaultErrors := func(t *testing.T, err error) {
		t.Helper()

		if err == nil {
			t.Fatal("expected decode error")
		}

		multiErr, ok := err.(MultiError)
		if !ok {
			t.Fatalf("expected MultiError, got %T: %v", err, err)
		}

		var foundDefaultError bool
		for _, itemErr := range multiErr {
			if itemErr == nil {
				continue
			}
			if itemErr.Error() == "required fields cannot have a default value" {
				foundDefaultError = true
			}
		}

		if !foundDefaultError {
			t.Fatalf("unexpected errors: %#v", multiErr)
		}
	}

	t.Run("struct field", func(t *testing.T) {
		type Inner struct {
			Value string `schema:"value,required,default:test"`
		}
		type Outer struct {
			Inner Inner `schema:"inner"`
		}

		var dst Outer
		err := NewDecoder().Decode(&dst, map[string][]string{})
		assertNestedDefaultErrors(t, err)
	})

	t.Run("pointer field", func(t *testing.T) {
		type Inner struct {
			Value string `schema:"value,required,default:test"`
		}
		type Outer struct {
			Inner *Inner `schema:"inner"`
		}

		dst := Outer{Inner: &Inner{}}
		err := NewDecoder().Decode(&dst, map[string][]string{})
		assertNestedDefaultErrors(t, err)
	})
}

func TestUnsupportedDefaultTypeDoesNotPanic(t *testing.T) {
	type D struct {
		Value [1]string `schema:"value,default:test"`
	}

	var dst D
	err := NewDecoder().Decode(&dst, map[string][]string{})
	if err == nil {
		t.Fatal("expected decode error")
	}

	multiErr, ok := err.(MultiError)
	if !ok {
		t.Fatalf("expected MultiError, got %T: %v", err, err)
	}

	itemErr := multiErr["default-Value"]
	if itemErr == nil {
		t.Fatalf("expected default-Value error, got %#v", multiErr)
	}

	const want = "default option is supported only on: bool, float variants, string, unit variants types or their corresponding pointers or slices"
	if itemErr.Error() != want {
		t.Fatalf("expected %q, got %q", want, itemErr.Error())
	}
}

func TestInvalidDefaultElementInSliceRaiseError(t *testing.T) {
	type D struct {
		A []int  `schema:"a,default:0|notInt"`
		B []bool `schema:"b,default:true|notInt"`
		// //uint types
		D []uint   `schema:"d,default:1|notInt"`
		E []uint8  `schema:"e,default:2|notInt"`
		F []uint16 `schema:"f,default:3|notInt"`
		G []uint32 `schema:"g,default:4|notInt"`
		H []uint64 `schema:"h,default:5|notInt"`
		// // int types
		N []int   `schema:"n,default:11|notInt"`
		O []int8  `schema:"o,default:12|notInt"`
		P []int16 `schema:"p,default:13|notInt"`
		Q []int32 `schema:"q,default:14|notInt"`
		R []int64 `schema:"r,default:15|notInt"`
		// // float
		X []float32 `schema:"c,default:2.2|notInt"`
		Y []float64 `schema:"c,default:3.3|notInt"`
	}
	d := D{}

	data := map[string][]string{}

	decoder := NewDecoder()

	err := decoder.Decode(&d, data)

	if err == nil {
		t.Error("if a different type exists, error should be raised")
	}

	dType := reflect.TypeOf(d)

	e, ok := err.(MultiError)
	if !ok || len(e) != dType.NumField() {
		t.Errorf("Expected %d errors, got %#v", dType.NumField(), err)
	}

	for i := 0; i < dType.NumField(); i++ {
		v := dType.Field(i)
		fieldKey := "default-" + string(v.Name)
		errMsg := fmt.Sprintf("failed setting default: notInt is not compatible with field %s type", string(v.Name))
		ferr := e[fieldKey]
		if strings.Compare(ferr.Error(), errMsg) != 0 {
			t.Errorf("%s: expected %s, got %#v\n", fieldKey, ferr.Error(), errMsg)
		}
	}
}

func TestInvalidDefaultsValuesHaveNoEffect(t *testing.T) {
	type D struct {
		B bool     `schema:"b,default:invalid"`
		C *float32 `schema:"c,default:notAFloat"`
		// uint types
		D uint   `schema:"d,default:notUint"`
		E uint8  `schema:"e,default:notUint"`
		F uint16 `schema:"f,default:notUint"`
		G uint32 `schema:"g,default:notUint"`
		H uint64 `schema:"h,default:notUint"`
		// uint types pointers
		I *uint   `schema:"i,default:notUint"`
		J *uint8  `schema:"j,default:notUint"`
		K *uint16 `schema:"k,default:notUint"`
		L *uint32 `schema:"l,default:notUint"`
		M *uint64 `schema:"m,default:notUint"`
		// int types
		N int   `schema:"n,default:notInt"`
		O int8  `schema:"o,default:notInt"`
		P int16 `schema:"p,default:notInt"`
		Q int32 `schema:"q,default:notInt"`
		R int64 `schema:"r,default:notInt"`
		// int types pointers
		S *int   `schema:"s,default:notInt"`
		T *int8  `schema:"t,default:notInt"`
		U *int16 `schema:"u,default:notInt"`
		V *int32 `schema:"v,default:notInt"`
		W *int64 `schema:"w,default:notInt"`
		// float
		X float32  `schema:"c,default:notAFloat"`
		Y float64  `schema:"c,default:notAFloat"`
		Z *float64 `schema:"c,default:notAFloat"`
	}

	d := D{}

	expected := D{}

	data := map[string][]string{}

	decoder := NewDecoder()

	err := decoder.Decode(&d, data)
	if err != nil {
		t.Errorf("decoding should succeed but got error: %q", err)
	}

	if !reflect.DeepEqual(expected, d) {
		t.Errorf("expected %v but got %v", expected, d)
	}
}

func TestDefaultsAreNotSupportedForStructsAndStructSlices(t *testing.T) {
	type C struct {
		C string `schema:"c"`
	}

	type D struct {
		S S1     `schema:"s,default:{f1:0}"`
		A []C    `schema:"a,default:{c:test1}|{c:test2}"`
		B []*int `schema:"b,default:12"`
		E *C     `schema:"e,default:{c:test3}"`
	}

	d := D{}

	data := map[string][]string{}

	decoder := NewDecoder()

	err := decoder.Decode(&d, data)

	expected := "default option is supported only on: bool, float variants, string, unit variants types or their corresponding pointers or slices"

	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Errorf("decoding should fail with error msg %s got %q", expected, err)
	}
}

func TestDefaultValueWithColon(t *testing.T) {
	t.Parallel()
	type D struct {
		URL string `schema:"url,default:http://localhost:8080"`
	}

	var d D
	decoder := NewDecoder()
	if err := decoder.Decode(&d, map[string][]string{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if d.URL != "http://localhost:8080" {
		t.Errorf("expected default url to be http://localhost:8080, got %s", d.URL)
	}
}

func TestDecoder_MaxSize(t *testing.T) {
	t.Parallel()

	type Nested struct {
		Val          int
		NestedValues []struct {
			NVal int
		}
	}
	type NestedSlices struct {
		Values []Nested
	}

	testcases := []struct {
		name            string
		maxSize         int
		decoderInput    func() (dst NestedSlices, src map[string][]string)
		expectedDecoded NestedSlices
		expectedErr     MultiError
	}{
		{
			name:    "no error on decoding under max size",
			maxSize: 10,
			decoderInput: func() (dst NestedSlices, src map[string][]string) {
				return dst, map[string][]string{
					"Values.1.Val":                 {"132"},
					"Values.1.NestedValues.1.NVal": {"1"},
					"Values.1.NestedValues.2.NVal": {"2"},
					"Values.1.NestedValues.3.NVal": {"3"},
				}
			},
			expectedDecoded: NestedSlices{
				Values: []Nested{
					{
						Val:          0,
						NestedValues: nil,
					},
					{
						Val: 132, NestedValues: []struct{ NVal int }{
							{NVal: 0},
							{NVal: 1},
							{NVal: 2},
							{NVal: 3},
						},
					},
				},
			},
			expectedErr: nil,
		},
		{
			name:    "error on decoding above max size",
			maxSize: 1,
			decoderInput: func() (dst NestedSlices, src map[string][]string) {
				return dst, map[string][]string{
					"Values.1.Val":                 {"132"},
					"Values.1.NestedValues.1.NVal": {"1"},
					"Values.1.NestedValues.2.NVal": {"2"},
					"Values.1.NestedValues.3.NVal": {"3"},
				}
			},
			expectedErr: MultiError{
				"Values.1.NestedValues.2.NVal": errors.New("slice index 2 is larger than the configured maxSize 1"),
				"Values.1.NestedValues.3.NVal": errors.New("slice index 3 is larger than the configured maxSize 1"),
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dec := NewDecoder()
			dec.MaxSize(tc.maxSize)
			dst, src := tc.decoderInput()
			err := dec.Decode(&dst, src)

			if tc.expectedErr != nil {
				var gotErr MultiError
				if !errors.As(err, &gotErr) {
					t.Errorf("decoder error is not of type %T", gotErr)
				}
				if !reflect.DeepEqual(gotErr, tc.expectedErr) {
					t.Errorf("expected %v, got %v", tc.expectedErr, gotErr)
				}
			} else {
				if !reflect.DeepEqual(dst, tc.expectedDecoded) {
					t.Errorf("expected %v, got %v", tc.expectedDecoded, dst)
				}
			}
		})
	}
}

func TestDefaultsAppliedOnlyWhenMissing(t *testing.T) {
	t.Parallel()

	type Data struct {
		B bool    `schema:"b,default:true"`
		I int     `schema:"i,default:5"`
		F float64 `schema:"f,default:1.5"`
		S []int   `schema:"s,default:1|2"`
	}

	dec := NewDecoder()

	// Values are explicitly set – no defaults should be applied
	withVals := Data{}
	if err := dec.Decode(&withVals, map[string][]string{
		"b": {"false"},
		"i": {"0"},
		"f": {"0"},
		"s": {},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if withVals.B {
		t.Errorf("B should be false when the value is set")
	}
	if withVals.I != 0 {
		t.Errorf("I should be 0 when the value is set, got %d", withVals.I)
	}
	if withVals.F != 0 {
		t.Errorf("F should be 0 when the value is set, got %f", withVals.F)
	}
	if len(withVals.S) != 0 {
		t.Errorf("S should be empty when the value is set, got %v", withVals.S)
	}

	// No values provided – defaults should be applied
	withoutVals := Data{}
	if err := dec.Decode(&withoutVals, map[string][]string{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !withoutVals.B {
		t.Errorf("B should default to true when missing")
	}
	if withoutVals.I != 5 {
		t.Errorf("Default I should be 5, got %d", withoutVals.I)
	}
	if withoutVals.F != 1.5 {
		t.Errorf("Default F should be 1.5, got %f", withoutVals.F)
	}
	if !reflect.DeepEqual(withoutVals.S, []int{1, 2}) {
		t.Errorf("Default S should be [1 2], got %v", withoutVals.S)
	}
}

func TestDecoder_SetMaxSize(t *testing.T) {
	t.Run("default maxsize should be equal to given constant", func(t *testing.T) {
		t.Parallel()
		dec := NewDecoder()
		if !reflect.DeepEqual(dec.maxSize, defaultMaxSize) {
			t.Errorf("unexpected default max size")
		}
	})

	t.Run("configured maxsize should be set properly", func(t *testing.T) {
		t.Parallel()
		configuredMaxSize := 50
		limitedMaxSizeDecoder := NewDecoder()
		limitedMaxSizeDecoder.MaxSize(configuredMaxSize)
		if !reflect.DeepEqual(limitedMaxSizeDecoder.maxSize, configuredMaxSize) {
			t.Errorf("invalid decoder maxsize, expected: %d, got: %d",
				configuredMaxSize, limitedMaxSizeDecoder.maxSize)
		}
	})
}

func TestTimeDurationDecoding(t *testing.T) {
	type DurationStruct struct {
		Timeout time.Duration `schema:"timeout"`
	}

	// Prepare the input data
	input := map[string][]string{
		"timeout": {"2s"},
	}

	// Create a decoder with a converter for time.Duration
	decoder := NewDecoder()
	decoder.RegisterConverter(time.Duration(0), func(s string) reflect.Value {
		d, err := time.ParseDuration(s)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(d)
	})

	var result DurationStruct
	err := decoder.Decode(&result, input)
	if err != nil {
		t.Fatalf("Failed to decode duration: %v", err)
	}

	// Expect 2 seconds
	if result.Timeout != 2*time.Second {
		t.Errorf("Expected 2s, got %v", result.Timeout)
	}
}

func TestTimeDurationDecodingInvalid(t *testing.T) {
	type DurationStruct struct {
		Timeout time.Duration `schema:"timeout"`
	}

	// Prepare the input data
	input := map[string][]string{
		"timeout": {"invalid-duration"},
	}

	// Create a decoder with a converter for time.Duration
	decoder := NewDecoder()
	decoder.RegisterConverter(time.Duration(0), func(s string) reflect.Value {
		// Attempt to parse the duration
		d, err := time.ParseDuration(s)
		if err != nil {
			// Return an invalid reflect.Value to trigger a conversion error
			return reflect.Value{}
		}
		return reflect.ValueOf(d)
	})

	var result DurationStruct
	err := decoder.Decode(&result, input)
	if err == nil {
		t.Error("Expected an error decoding invalid duration, got nil")
	}
}

func TestMultipleConversionErrors(t *testing.T) {
	type Fields struct {
		IntField  int           `schema:"int_field"`
		BoolField bool          `schema:"bool_field"`
		Duration  time.Duration `schema:"duration_field"`
	}

	input := map[string][]string{
		"int_field":      {"invalid-int"},
		"bool_field":     {"invalid-bool"},
		"duration_field": {"invalid-duration"},
	}

	decoder := NewDecoder()
	decoder.RegisterConverter(time.Duration(0), func(s string) reflect.Value {
		d, err := time.ParseDuration(s)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(d)
	})

	var s Fields
	err := decoder.Decode(&s, input)
	if err == nil {
		t.Fatal("Expected multiple conversion errors, got nil")
	}

	// Check that all errors are reported (at least 3).
	mErr, ok := err.(MultiError)
	if !ok {
		t.Fatalf("Expected MultiError, got %T", err)
	}
	if len(mErr) < 3 {
		t.Errorf("Expected at least 3 errors, got %d: %v", len(mErr), mErr)
	}
}

func TestDecoderMultipartFiles(t *testing.T) {
	type S struct {
		A string `schema:"a,required"`
		B int    `schema:"b,required"`
		C bool   `schema:"c,required"`
		D struct {
			E  float64                  `schema:"e,required"`
			F  *multipart.FileHeader    `schema:"f,required"`
			F2 []*multipart.FileHeader  `schema:"f2,required"`
			F3 *[]*multipart.FileHeader `schema:"f3,required"`
			F4 *multipart.FileHeader    `schema:"f4,required"`
		} `schema:"d,required"`
		G *[]*multipart.FileHeader `schema:"g,required"`
		J []struct {
			K *[]*multipart.FileHeader `schema:"k,required"`
		} `schema:"j,required"`
	}
	s := S{}
	data := map[string][]string{
		"a":   {"abc"},
		"b":   {"123"},
		"c":   {"true"},
		"d.e": {"3.14"},
	}

	// Create dummy file headers for testing
	dummyFile := &multipart.FileHeader{
		Filename: "test.txt",
		Size:     4,
	}

	dummyFile2 := &multipart.FileHeader{
		Filename: "test2.txt",
		Size:     4,
	}

	dummyFile3 := &multipart.FileHeader{
		Filename: "test3.txt",
		Size:     4,
	}

	// Create slice for file headers
	fileHeaders := map[string][]*multipart.FileHeader{
		"d.f":   {dummyFile, dummyFile2},
		"d.f2":  {dummyFile2, dummyFile3},
		"d.f3":  {dummyFile, dummyFile2, dummyFile3},
		"d.f4":  {},
		"g":     {dummyFile, dummyFile2},
		"j.0.k": {dummyFile, dummyFile2},
		"j.1.k": {dummyFile2, dummyFile3},
	}

	decoder := NewDecoder()
	err := decoder.Decode(&s, data, fileHeaders)
	// The empty list holds no file, so d.f4 is missing, as a key with no values would leave it.
	if want := (MultiError{"d.f4": EmptyFieldError{Key: "d.f4"}}); !reflect.DeepEqual(err, want) {
		t.Fatalf("Failed to decode: got %v, want %v", err, want)
	}

	if s.A != "abc" {
		t.Errorf("Expected A to be 'abc', got %s", s.A)
	}

	if s.B != 123 {
		t.Errorf("Expected B to be 123, got %d", s.B)
	}

	if s.C != true {
		t.Errorf("Expected C to be true, got %t", s.C)
	}

	if s.D.E != 3.14 {
		t.Errorf("Expected D.E to be 3.14, got %f", s.D.E)
	}

	if s.D.F == nil {
		t.Error("Expected D.F to be a file header, got nil")
	}

	if s.D.F2 == nil {
		t.Error("Expected D.F2 to be a slice of file headers, got nil")
	}

	if s.D.F3 == nil {
		t.Error("Expected D.F3 to be a pointer to a slice of file headers, got nil")
	}

	if s.D.F4 != nil {
		fmt.Print(s.D.F4)
		t.Error("Expected D.F4 to be nil, got a file header")
	}

	if s.G == nil {
		t.Error("Expected G to be a pointer to a slice of file headers, got nil")
	}

	if len(s.D.F2) != 2 {
		t.Errorf("Expected D.F2 to have 2 file headers, got %d", len(s.D.F2))
	}

	if len(*s.D.F3) != 3 {
		t.Errorf("Expected D.F3 to have 3 file headers, got %d", len(*s.D.F3))
	}

	if len(*s.G) != 2 {
		t.Errorf("Expected G to have 2 file headers, got %d", len(*s.G))
	}

	if s.D.F.Filename != "test.txt" {
		t.Errorf("Expected D.F.Filename to be 'test.txt', got %s", s.D.F.Filename)
	}

	if s.D.F2[0].Filename != "test2.txt" {
		t.Errorf("Expected D.F2[0].Filename to be 'test2.txt', got %s", s.D.F2[0].Filename)
	}

	if s.D.F2[1].Filename != "test3.txt" {
		t.Errorf("Expected D.F2[1].Filename to be 'test3.txt', got %s", s.D.F2[1].Filename)
	}

	if (*s.D.F3)[0].Filename != "test.txt" {
		t.Errorf("Expected D.F3[0].Filename to be 'test.txt', got %s", (*s.D.F3)[0].Filename)
	}

	if (*s.D.F3)[1].Filename != "test2.txt" {
		t.Errorf("Expected D.F3[1].Filename to be 'test2.txt', got %s", (*s.D.F3)[1].Filename)
	}

	if (*s.D.F3)[2].Filename != "test3.txt" {
		t.Errorf("Expected D.F3[2].Filename to be 'test3.txt', got %s", (*s.D.F3)[2].Filename)
	}

	if (*s.G)[0].Filename != "test.txt" {
		t.Errorf("Expected G[0].Filename to be 'test.txt', got %s", (*s.G)[0].Filename)
	}

	if (*s.G)[1].Filename != "test2.txt" {
		t.Errorf("Expected G[1].Filename to be 'test2.txt', got %s", (*s.G)[1].Filename)
	}

	if s.J[0].K == nil {
		t.Error("Expected J[0].K to be a pointer to a slice of file headers, got nil")
	}

	if s.J[1].K == nil {
		t.Error("Expected J[1].K to be a pointer to a slice of file headers, got nil")
	}

	if len(*s.J[0].K) != 2 {
		t.Errorf("Expected J[0].K to have 2 file headers, got %d", len(*s.J[0].K))
	}

	if len(*s.J[1].K) != 2 {
		t.Errorf("Expected J[1].K to have 2 file headers, got %d", len(*s.J[1].K))
	}

	if (*s.J[0].K)[0].Filename != "test.txt" {
		t.Errorf("Expected J[0].K[0].Filename to be 'test.txt', got %s", (*s.J[0].K)[0].Filename)
	}

	if (*s.J[0].K)[1].Filename != "test2.txt" {
		t.Errorf("Expected J[0].K[1].Filename to be 'test2.txt', got %s", (*s.J[0].K)[1].Filename)
	}

	if (*s.J[1].K)[0].Filename != "test2.txt" {
		t.Errorf("Expected J[1].K[0].Filename to be 'test2.txt', got %s", (*s.J[1].K)[0].Filename)
	}

	if (*s.J[1].K)[1].Filename != "test3.txt" {
		t.Errorf("Expected J[1].K[1].Filename to be 'test3.txt', got %s", (*s.J[1].K)[1].Filename)
	}
}

func BenchmarkDecoderMultipartFiles(b *testing.B) {
	type S struct {
		A string `schema:"a,required"`
		B int    `schema:"b,required"`
		C bool   `schema:"c,required"`
		D struct {
			E  float64                 `schema:"e,required"`
			F  *multipart.FileHeader   `schema:"f,required"`
			F2 []*multipart.FileHeader `schema:"f2,required"`
		} `schema:"d,required"`
		G *[]*multipart.FileHeader `schema:"g,required"`
	}
	s := S{}
	data := map[string][]string{
		"a":   {"abc"},
		"b":   {"123"},
		"c":   {"true"},
		"d.e": {"3.14"},
	}

	// Create dummy file headers for testing
	dummyFile := &multipart.FileHeader{
		Filename: "test.txt",
		Size:     4,
	}

	dummyFile2 := &multipart.FileHeader{
		Filename: "test2.txt",
		Size:     4,
	}

	dummyFile3 := &multipart.FileHeader{
		Filename: "test3.txt",
		Size:     4,
	}

	// Create slice for file headers
	fileHeaders := map[string][]*multipart.FileHeader{
		"d.f":  {dummyFile, dummyFile2},
		"d.f2": {dummyFile2, dummyFile3},
		"g":    {dummyFile, dummyFile2},
	}

	decoder := NewDecoder()
	var err error
	for b.Loop() {
		err = decoder.Decode(&s, data, fileHeaders)
	}

	if err != nil {
		b.Fatalf("Failed to decode: %v", err)
	}
}

func TestIsMultipartFile(t *testing.T) {
	t.Parallel()

	tc := []struct {
		typ      reflect.Type
		input    map[string][]string
		expected bool
	}{
		{
			typ:      reflect.TypeFor[string](),
			expected: false,
		},
		{
			typ:      reflect.TypeFor[[]string](),
			expected: false,
		},
		{
			typ:      reflect.TypeFor[[]*multipart.FileHeader](),
			expected: true,
		},
		{
			typ:      reflect.TypeFor[multipart.FileHeader](),
			expected: false,
		},
		{
			typ:      reflect.TypeFor[*multipart.FileHeader](),
			expected: true,
		},
		{
			typ:      reflect.TypeFor[[]multipart.FileHeader](),
			expected: false,
		},
		{
			typ:      reflect.TypeFor[*[]*multipart.FileHeader](),
			expected: true,
		},
	}

	for _, tt := range tc {
		if isMultipartField(tt.typ) != tt.expected {
			t.Errorf("Expected %v, got %v", tt.expected, isMultipartField(tt.typ))
		}
	}
}

func BenchmarkIsMultipartFile(b *testing.B) {
	cases := []struct {
		typ reflect.Type
	}{
		{
			typ: reflect.TypeFor[string](),
		},
		{
			typ: reflect.TypeFor[[]string](),
		},
		{
			typ: reflect.TypeFor[[]*multipart.FileHeader](),
		},
		{
			typ: reflect.TypeFor[multipart.FileHeader](),
		},
		{
			typ: reflect.TypeFor[*multipart.FileHeader](),
		},
		{
			typ: reflect.TypeFor[[]multipart.FileHeader](),
		},
		{
			typ: reflect.TypeFor[*[]*multipart.FileHeader](),
		},
	}

	for i, bc := range cases {
		b.Run(fmt.Sprintf("IsMultipartFile-%d", i), func(b *testing.B) {
			for b.Loop() {
				isMultipartField(bc.typ)
			}
		})
	}
}

func TestHandleMultipartField(t *testing.T) {
	t.Parallel()

	// Create dummy file headers for testing
	dummyFile := &multipart.FileHeader{
		Filename: "test.txt",
		Size:     4,
	}

	files := map[string][]*multipart.FileHeader{
		"f": {dummyFile},
	}

	type S struct {
		F  *multipart.FileHeader    `schema:"f,required"`
		F2 []*multipart.FileHeader  `schema:"f2,required"`
		F3 *[]*multipart.FileHeader `schema:"f3,required"`
		F4 string                   `schema:"f4,required"`
	}

	s := S{}
	rv := reflect.ValueOf(&s).Elem()

	ok := handleMultipartField(rv.FieldByName("F"), files["f"])
	if !ok {
		t.Error("Expected handleMultipartField to return true")
	}

	ok = handleMultipartField(rv.FieldByName("F2"), files["f"])
	if !ok {
		t.Error("Expected handleMultipartField to return true")
	}

	ok = handleMultipartField(rv.FieldByName("F3"), files["f"])
	if !ok {
		t.Error("Expected handleMultipartField to return true")
	}

	ok = handleMultipartField(rv.FieldByName("F4"), files["f"])
	if ok {
		t.Error("Expected handleMultipartField to return false")
	}

	if s.F == nil {
		t.Error("Expected F to be a file header, got nil")
	}

	if s.F2 == nil {
		t.Error("Expected F2 to be a slice of file headers, got nil")
	}

	if s.F3 == nil {
		t.Error("Expected F3 to be a pointer to a slice of file headers, got nil")
	}

	if len(s.F2) != 1 {
		t.Errorf("Expected F2 to have 1 file header, got %d", len(s.F2))
	}

	if len(*s.F3) != 1 {
		t.Errorf("Expected F3 to have 1 file header, got %d", len(*s.F3))
	}

	if s.F.Filename != "test.txt" {
		t.Errorf("Expected F.Filename to be 'test.txt', got %s", s.F.Filename)
	}

	if s.F2[0].Filename != "test.txt" {
		t.Errorf("Expected F2[0].Filename to be 'test.txt', got %s", s.F2[0].Filename)
	}

	if (*s.F3)[0].Filename != "test.txt" {
		t.Errorf("Expected F3[0].Filename to be 'test.txt', got %s", (*s.F3)[0].Filename)
	}
}

// A negative index names no element. On 32-bit ints it would wrap to a large
// one.
func TestDecodeNegativeIndexIsUnknown(t *testing.T) {
	t.Parallel()

	type R struct {
		N1 []*struct {
			Value string
		}
	}
	for _, key := range []string{"n1.-1.value", "n1.-4294951296.value", "n1.-9223372036854775808.value"} {
		d := NewDecoder()
		if _, err := d.cache.parsePath(key, reflect.TypeFor[R]()); !errors.Is(err, errInvalidPath) {
			t.Fatalf("%s: parsed with %v, want an invalid path", key, err)
		}
		var s R
		if err := d.Decode(&s, map[string][]string{key: {"Foo"}}); !reflect.DeepEqual(err, MultiError{key: UnknownKeyError{Key: key}}) || s.N1 != nil {
			t.Fatalf("%s: got %v and %d elements, want an unknown key and none", key, err, len(s.N1))
		}
	}
}

func TestDecodeIndexExceedsParserLimit(t *testing.T) {
	type R struct {
		N1 []*struct {
			Value string
		}
	}
	data := map[string][]string{
		"n1.1001.value": {"Foo"},
	}

	s := new(R)
	decoder := NewDecoder()
	err := decoder.Decode(s, data)
	if err == nil {
		t.Fatal("Expected an error when index exceeds parser limit")
	}

	expected := MultiError{"n1.1001.value": errIndexTooLarge}
	if !reflect.DeepEqual(err, expected) {
		t.Fatalf("Expected %v, got: %v", expected, err)
	}
}

func TestDecodePathDepthLimit(t *testing.T) {
	t.Parallel()
	type node struct {
		Name     string `schema:"name"`
		Children []node `schema:"children"`
	}
	type comment struct {
		Parent *comment `schema:"parent"`
		Text   string   `schema:"text,default:none"`
	}
	tests := []struct {
		dst          func() any
		level, field string
	}{
		{func() any { return new(node) }, "children.0.", "name"},
		{func() any { return new(comment) }, "parent.", "text"},
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	for _, tt := range tests {
		key := strings.Repeat(tt.level, maxPathDepth-1) + tt.field
		if err := d.Decode(tt.dst(), map[string][]string{key: {"x"}}); err != nil {
			t.Fatalf("%d fields: %v", maxPathDepth, err)
		}
		key = tt.level + key
		err := d.Decode(tt.dst(), map[string][]string{key: {"x"}})
		if want := (MultiError{key: errPathTooDeep}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%d fields: got %v, want %v", maxPathDepth+1, err, want)
		}
	}
}

// The fields of these structs are few enough for direct paths, which have to stop where the parser does.
func TestDecodeDirectPathDepthLimit(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[struct{ Name string }]()
	for fields := 2; fields <= maxPathDepth+1; fields++ {
		typ = reflect.StructOf([]reflect.StructField{{Name: "P", Type: reflect.PointerTo(typ)}})
		key := strings.Repeat("P.", fields-1) + "Name"
		err := NewDecoder().Decode(reflect.New(typ).Interface(), map[string][]string{key: {"x"}})
		var want error
		if fields > maxPathDepth {
			want = MultiError{key: errPathTooDeep}
		}
		if !reflect.DeepEqual(err, want) {
			t.Fatalf("%d fields: got %v, want %v", fields, err, want)
		}
	}
}

func TestDecodeNestedSliceLimit(t *testing.T) {
	t.Parallel()
	type node struct {
		Name     string `schema:"name"`
		Children []node `schema:"children"`
	}
	// Each key grows one slice of maxParserIndex+1 nodes below its first index.
	fit := maxAllocBytes / ((maxParserIndex + 1) * int(reflect.TypeFor[node]().Size()))
	keys, values := make([]string, fit+2), make([]string, fit+2)
	for i := range keys {
		keys[i] = "children." + strconv.Itoa(i) + ".children." + strconv.Itoa(maxParserIndex) + ".name"
		values[i] = "x"
	}
	// The refused key takes nothing from the budget, so what is left still fits a small one.
	keys[fit+1] = "children." + strconv.Itoa(fit+1) + ".children.0.name"
	// The outer slice has its length already, so only the slices below its elements grow;
	// TestDecodeCountsRootSliceGrowth counts the outer one growing.
	presized := func(n int) *node { return &node{Children: make([]node, n)} }
	d := NewDecoder()
	if err := d.DecodeValues(presized(fit+2), keys[:fit], values[:fit]); err != nil {
		t.Fatalf("%d keys: %v", fit, err)
	}
	err := d.DecodeValues(presized(fit+2), keys, values)
	if want := (MultiError{keys[fit]: errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("%d keys: got %v, want %v", fit+2, err, want)
	}
	// Inside a slice element an ascending fill grows geometrically too, so it reaches the index limit.
	// The other key keeps the pairs that follow the first from telling how far it goes.
	const fill = maxParserIndex + 1
	keys, values = make([]string, fill+1), make([]string, fill+1)
	keys[1], values[1] = "name", "x"
	for i := range fill {
		at := i + min(i, 1)
		keys[at], values[at] = "children.0.children."+strconv.Itoa(i)+".name", "x"
	}
	dst := presized(1)
	if err := NewDecoder().DecodeValues(dst, keys, values); err != nil {
		t.Fatalf("ascending fill: %v", err)
	}
	if got := dst.Children[0].Children; len(got) != fill || cap(got) == len(got) {
		t.Fatalf("ascending fill: len %d, cap %d: want room reserved ahead", len(got), cap(got))
	}
}

func TestDecodeNestedSliceLimitThroughPointers(t *testing.T) {
	t.Parallel()
	type item struct {
		Name string `schema:"name"`
		Note string
		N    int
	}
	type tree struct {
		Left  *tree  `schema:"l"`
		Right *tree  `schema:"r"`
		Items []item `schema:"items"`
	}
	// Every key reaches the slice of another node at its first index; the nodes no earlier key reached count too.
	used := func(keys int) int {
		n := keys * (maxParserIndex + 1) * int(reflect.TypeFor[item]().Size())
		for depth := 1; depth <= 10; depth++ {
			n += min(keys, 1<<depth) * int(reflect.TypeFor[tree]().Size())
		}
		return n
	}
	fit := 0
	for used(fit+1) <= maxAllocBytes {
		fit++
	}
	keys, values := make([]string, fit+1), make([]string, fit+1)
	for i := range keys {
		var b strings.Builder
		for j := range 10 {
			b.WriteString([2]string{"l.", "r."}[i>>j&1])
		}
		keys[i] = b.String() + "items." + strconv.Itoa(maxParserIndex) + ".name"
		values[i] = "x"
	}
	d := NewDecoder()
	if err := d.DecodeValues(new(tree), keys[:fit], values[:fit]); err != nil {
		t.Fatalf("%d keys: %v", fit, err)
	}
	err := d.DecodeValues(new(tree), keys, values)
	if want := (MultiError{keys[fit]: errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("%d keys: got %v, want %v", fit+1, err, want)
	}
	// Such a slice filled in ascending order grows geometrically, so it fits as well.
	keys, values = make([]string, maxParserIndex+1), make([]string, maxParserIndex+1)
	for i := range keys {
		keys[i], values[i] = "l.items."+strconv.Itoa(i)+".name", "x"
	}
	if err := d.DecodeValues(new(tree), keys, values); err != nil {
		t.Fatalf("ascending fill: %v", err)
	}
}

func TestDecodeFirstIndexGrowsGeometrically(t *testing.T) {
	t.Parallel()
	type item struct {
		Name string `schema:"name"`
		Note string
		N    int
	}
	type tree struct {
		Left  *tree  `schema:"l"`
		Right *tree  `schema:"r"`
		Items []item `schema:"items"`
	}
	keys, values := make([]string, maxParserIndex+1), make([]string, maxParserIndex+1)
	for i := range keys {
		keys[i], values[i] = "l.items."+strconv.Itoa(i)+".name", "x"
	}
	var dst tree
	if err := NewDecoder().DecodeValues(&dst, keys, values); err != nil {
		t.Fatal(err)
	}
	if got := dst.Left.Items; len(got) != len(keys) || cap(got) == len(got) {
		t.Fatalf("len %d, cap %d: want room reserved ahead", len(got), cap(got))
	}
	// A slice the call grows after eight others does as well.
	keys, values = nil, nil
	for _, p := range []string{"l.", "r.", "l.l.", "l.r.", "r.l.", "r.r.", "l.l.l.", "l.l.r."} {
		keys, values = append(keys, p+"items.0.name"), append(values, "x")
	}
	for i := range maxParserIndex + 1 {
		keys, values = append(keys, "r.r.r.items."+strconv.Itoa(i)+".name"), append(values, "x")
	}
	dst = tree{}
	if err := NewDecoder().DecodeValues(&dst, keys, values); err != nil {
		t.Fatal(err)
	}
	if got := dst.Right.Right.Right.Items; len(got) != maxParserIndex+1 || cap(got) == len(got) {
		t.Fatalf("ninth slice: len %d, cap %d: want room reserved ahead", len(got), cap(got))
	}
}

// A slice field of the destination itself counts the room each growth by index
// adds. An index into a large element type is refused once the array would pass
// the budget, and room reserved ahead stops at what the budget can still take.
func TestDecodeCountsRootSliceGrowth(t *testing.T) {
	t.Parallel()
	type row struct {
		Name string `schema:"name"`
		Pad  [64 << 10]byte
	}
	type dst struct {
		Rows []row `schema:"rows"`
	}
	size := int(reflect.TypeFor[row]().Size())
	most, doubled := maxAllocBytes/size, maxAllocBytes/(2*size) // rows the budget holds, and holds twice over
	for _, tt := range []struct {
		n, room int // rows a key's index asks for, and the room the slice gets, 0 if refused
	}{
		{doubled, 2 * doubled},
		{doubled + 1, most},
		{most, most},
		{most + 1, 0},
		{maxParserIndex + 1, 0},
	} {
		var s dst
		key := "rows." + strconv.Itoa(tt.n-1) + ".name"
		err := NewDecoder().Decode(&s, map[string][]string{key: {"x"}})
		if tt.room == 0 {
			if want := (MultiError{key: errAllocLimit}); !reflect.DeepEqual(err, want) || s.Rows != nil {
				t.Errorf("%s: got %v and %d rows, want %v and none", key, err, len(s.Rows), want)
			}
			continue
		}
		if err != nil || len(s.Rows) != tt.n || cap(s.Rows) != tt.room || s.Rows[tt.n-1].Name != "x" {
			t.Errorf("%s: got %v and %d rows with room for %d, want %d with room for %d", key, err, len(s.Rows), cap(s.Rows), tt.n, tt.room)
		}
	}
}

// Rows that fit the budget together fill up to the index limit in any key
// order. The arrays a slice grows out of count once and not again with every
// growth, even beside an embedded pointer.
func TestDecodeRootSliceFillsWithinBudget(t *testing.T) {
	t.Parallel()
	type row struct {
		Name string `schema:"name"`
		Pad  [8 << 10]byte
	}
	type Extra struct{ N int }
	type plain struct {
		Rows []row `schema:"rows"`
	}
	type embedding struct {
		*Extra
		Rows []row `schema:"rows"`
	}
	keys, values := make([]string, maxParserIndex+1), make([]string, maxParserIndex+1)
	src := make(map[string][]string, len(keys))
	for i := range keys {
		keys[i], values[i] = "rows."+strconv.Itoa(i)+".name", "x"
		src[keys[i]] = values[i : i+1]
	}
	d := NewDecoder()
	rows := func(dst any) int { return reflect.ValueOf(dst).Elem().FieldByName("Rows").Len() }
	for _, dst := range []func() any{func() any { return new(plain) }, func() any { return new(embedding) }} {
		asc, shuffled := dst(), dst()
		if err := d.DecodeValues(asc, keys, values); err != nil || rows(asc) != len(keys) {
			t.Fatalf("%T ascending: got %v and %d rows, want %d", asc, err, rows(asc), len(keys))
		}
		if err := d.Decode(shuffled, src); err != nil || rows(shuffled) != len(keys) {
			t.Fatalf("%T map order: got %v and %d rows, want %d", shuffled, err, rows(shuffled), len(keys))
		}
	}
}

// A slice below an index grows geometrically as a root slice does, counting the
// room each growth adds, or at once to the room that the pairs of its elements
// need. Rows filled in index order, as a browser sends a form, therefore fit in any
// key order, while rows past the budget are still refused.
func TestDecodeNestedSliceFillsWithinBudget(t *testing.T) {
	t.Parallel()
	type item struct{ A, B int }
	type row struct {
		Items []item `schema:"items"`
	}
	type form struct {
		Rows []row `schema:"rows"`
	}
	const items = maxParserIndex + 1
	ascending := func(rows int) (keys, values []string) {
		for r := range rows {
			for i := range items {
				keys = append(keys, "rows."+strconv.Itoa(r)+".items."+strconv.Itoa(i)+".a")
				values = append(values, strconv.Itoa(i))
			}
		}
		return keys, values
	}
	keys, values := ascending(2)
	src := pairsMap(keys, values)
	d := NewDecoder()
	check := func(name string, f *form, err error, fitted bool) {
		t.Helper()
		if err != nil || len(f.Rows) != 2 {
			t.Fatalf("%s: got %v and %d rows, want 2", name, err, len(f.Rows))
		}
		for r, row := range f.Rows {
			if len(row.Items) != items || row.Items[items-1].A != items-1 || fitted && cap(row.Items) != items {
				t.Fatalf("%s: row %d has len %d, cap %d", name, r, len(row.Items), cap(row.Items))
			}
		}
	}
	var asc, desc, shuffled form
	check("ascending", &asc, d.DecodeValues(&asc, keys, values), true)
	slices.Reverse(keys)
	slices.Reverse(values)
	check("descending", &desc, d.DecodeValues(&desc, keys, values), true)
	check("map order", &shuffled, d.Decode(&shuffled, src), false)

	// Rows of large items. Those the budget holds fill, the rest are refused,
	// and the arrays left in the destination stay within the budget.
	type bigItem struct {
		A   int `schema:"a"`
		Pad [1 << 10]byte
	}
	type bigForm struct {
		Rows []struct {
			Items []bigItem `schema:"items"`
		} `schema:"rows"`
	}
	const rows = 16
	size := int(reflect.TypeFor[bigItem]().Size())
	full := maxAllocBytes / (2 * items * size) // rows that fit with every growth reserving ahead
	keys, values = ascending(rows)
	var big bigForm
	err := d.DecodeValues(&big, keys, values)
	var errs MultiError
	if !errors.As(err, &errs) || len(errs) == 0 {
		t.Fatalf("%d rows: got %v, want keys refused", rows, err)
	}
	for key, e := range errs {
		if !errors.Is(e, errAllocLimit) {
			t.Fatalf("%s: got %v, want %v", key, e, errAllocLimit)
		}
	}
	held := cap(big.Rows) * int(reflect.TypeFor[struct{ Items []bigItem }]().Size())
	for r, row := range big.Rows {
		if r < full && len(row.Items) != items {
			t.Fatalf("row %d: got %d items, want %d", r, len(row.Items), items)
		}
		held += cap(row.Items) * size
	}
	if held > maxAllocBytes {
		t.Fatalf("%d rows hold %d bytes, past the budget of %d", rows, held, maxAllocBytes)
	}
}

func TestDecodeCountsPointerTargets(t *testing.T) {
	t.Parallel()
	type Pad struct{ B [maxAllocBytes / 40]byte }
	type chain struct {
		L    *chain `schema:"l"`
		Name string `schema:"name"`
		Pad
	}
	type embedded struct {
		*Pad
		L    *embedded `schema:"l"`
		Name string    `schema:"name"`
	}
	pad := int(reflect.TypeFor[Pad]().Size())
	tests := []struct {
		dst        func() any
		first, per int    // what the first key allocates on top of per, and what each key does
		walk       string // the walk's error, where the refused key leaves a node without its embedded pointer
	}{
		{func() any { return new(chain) }, 0, int(reflect.TypeFor[chain]().Size()), ""},
		{func() any { return new(embedded) }, pad, int(reflect.TypeFor[embedded]().Size()) + pad, "default-Pad"},
	}
	for _, tt := range tests {
		// Each key reaches one node deeper than the last.
		fit := (maxAllocBytes - tt.first) / tt.per
		keys, values := make([]string, fit+1), make([]string, fit+1)
		for i := range keys {
			keys[i], values[i] = strings.Repeat("l.", i+1)+"name", "x"
		}
		d := NewDecoder()
		if err := d.DecodeValues(tt.dst(), keys[:fit], values[:fit]); err != nil {
			t.Fatalf("%d keys: %v", fit, err)
		}
		err := d.DecodeValues(tt.dst(), keys, values)
		want := MultiError{keys[fit]: errAllocLimit}
		if tt.walk != "" {
			want[tt.walk] = errAllocLimit
		}
		if !reflect.DeepEqual(err, want) {
			t.Fatalf("%d keys: got %v, want %v", fit+1, err, want)
		}
	}
}

// A slice decoded from a key's values counts toward the budget wherever it is.
// The room it reserves is the client's count of values and commas, so it counts
// even when the empty items are dropped, as they are without ZeroEmpty.
func TestDecodeCountsValueSlices(t *testing.T) {
	t.Parallel()
	type item struct {
		Nums []int `schema:"nums"`
	}
	type dst struct {
		P     *item            `schema:"p"`
		PI    *[]int           `schema:"pi"`
		M     map[string][]int `schema:"m"`
		Ints  []int            `schema:"ints"`
		I32   []int32          `schema:"i32"`
		Strs  []string         `schema:"strs"`
		Items []item           `schema:"items"`
	}
	// The destination's own slices start out set, so a refused key can be seen to leave them be.
	fresh := func() *dst { return &dst{Ints: []int{7}, I32: []int32{7}, Strs: []string{"7"}} }
	intSize := int(reflect.TypeFor[int]().Size())
	commas := func(n int) []string { return []string{strings.Repeat(",", n-1)} } // n empty items
	words := func(n int) []string { return slices.Repeat([]string{"x"}, n) }
	tests := []struct {
		key       string
		zeroEmpty bool
		fit       int                  // elements the budget holds
		values    func(n int) []string // values that decode to n elements
		get       func(*dst) any       // the slice the key decodes to
		keepsAll  bool                 // whether a key that fits keeps every element, or none
	}{
		{"ints", false, maxAllocBytes / intSize, commas, func(d *dst) any { return d.Ints }, false},
		{"ints", true, maxAllocBytes / intSize, commas, func(d *dst) any { return d.Ints }, true},
		{"i32", true, maxAllocBytes / int(reflect.TypeFor[int32]().Size()), commas, func(d *dst) any { return d.I32 }, true},
		{"strs", false, maxAllocBytes / int(reflect.TypeFor[string]().Size()), words, func(d *dst) any { return d.Strs }, true},
		// The slice of the destination the path grows comes out of the same budget, with the room
		// it reserves ahead.
		{"items.0.nums", true, (maxAllocBytes - 2*int(reflect.TypeFor[item]().Size())) / intSize, commas, func(d *dst) any {
			if len(d.Items) == 0 {
				return []int(nil)
			}
			return d.Items[0].Nums
		}, true},
		// The node the path allocates comes out of the same budget.
		{"p.nums", true, (maxAllocBytes - int(reflect.TypeFor[item]().Size())) / intSize, commas, func(d *dst) any {
			if d.P == nil {
				return []int(nil)
			}
			return d.P.Nums
		}, true},
		// So does the slice a pointer field points to, after the pointer's target.
		{"pi", true, (maxAllocBytes - int(reflect.TypeFor[[]int]().Size())) / intSize, commas, func(d *dst) any {
			if d.PI == nil {
				return []int(nil)
			}
			return *d.PI
		}, true},
		{"m.k", true, maxAllocBytes / intSize, commas, func(d *dst) any { return d.M["k"] }, true},
	}
	for _, tt := range tests {
		d := NewDecoder()
		d.ZeroEmpty(tt.zeroEmpty)
		s := fresh()
		if err := d.Decode(s, map[string][]string{tt.key: tt.values(tt.fit)}); err != nil {
			t.Fatalf("%s, %d elements: %v", tt.key, tt.fit, err)
		}
		want := 0
		if tt.keepsAll {
			want = tt.fit
		}
		if got := reflect.ValueOf(tt.get(s)).Len(); got != want {
			t.Fatalf("%s, %d elements: decoded %d, want %d", tt.key, tt.fit, got, want)
		}
		s = fresh()
		err := d.Decode(s, map[string][]string{tt.key: tt.values(tt.fit + 1)})
		if want := (MultiError{tt.key: errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%s, %d elements: got %v, want %v", tt.key, tt.fit+1, err, want)
		}
		// The slice the key names is not set. The pointers and elements its path walked through
		// stay allocated, as they do for a value that does not convert, and so does a pointer
		// field's target, which the slice would have gone into.
		was := fresh()
		switch tt.key {
		case "items.0.nums":
			was.Items = make([]item, 1)
		case "p.nums":
			was.P = new(item)
		case "pi":
			was.PI = new([]int)
		}
		if !reflect.DeepEqual(s, was) {
			t.Fatalf("%s, %d elements: the refused key left P %v, PI %v, %d items, %d map entries and %d, %d and %d elements",
				tt.key, tt.fit+1, s.P, s.PI, len(s.Items), len(s.M), len(s.Ints), len(s.I32), len(s.Strs))
		}
	}
}

// decodeBuiltinSlice charges an element by its kind's entry in builtinKindSize,
// so every kind a builtin converter decodes needs its true size there. A
// missing one would count for nothing.
func TestBuiltinKindSizeCoversEveryConverterKind(t *testing.T) {
	t.Parallel()
	byKind := map[reflect.Kind]reflect.Type{}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[bool](), reflect.TypeFor[string](), reflect.TypeFor[float32](), reflect.TypeFor[float64](),
		reflect.TypeFor[int](), reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[int32](), reflect.TypeFor[int64](),
		reflect.TypeFor[uint](), reflect.TypeFor[uint8](), reflect.TypeFor[uint16](), reflect.TypeFor[uint32](), reflect.TypeFor[uint64](),
	} {
		byKind[typ.Kind()] = typ
	}
	for k := range builtinConverters {
		typ, ok := byKind[k]
		if !ok {
			t.Fatalf("no type to check builtin converter kind %v against", k)
		}
		if int(k) >= len(builtinKindSize) || builtinKindSize[k] != typ.Size() {
			t.Errorf("%v: builtinKindSize has no entry of %d bytes", k, typ.Size())
		}
	}
}

// A list can keep none of what its counts reserved, as empty items are dropped
// without ZeroEmpty. It then holds an empty slice with no room, however little
// it reserved. A list that keeps at most half, and leaves more than sliceBudget
// unfilled, holds a slice of exactly what it keeps.
func TestDecodeDroppedItemsKeepNoRoom(t *testing.T) {
	t.Parallel()
	type S struct {
		Ints []int    `schema:"ints"` // the native loop
		I32  []int32  `schema:"i32"`  // the reflect loop
		Strs []string `schema:"strs"` // values, which are not split
	}
	commas := strings.Repeat(",", 2000)
	for _, c := range []struct {
		kept int
		data map[string][]string
	}{
		{0, map[string][]string{"ints": {commas}, "i32": {commas, ""}, "strs": make([]string, 1000)}},
		// Too small to leave sliceBudget unfilled: only keeping nothing calls for the empty slice.
		{0, map[string][]string{"ints": {""}, "i32": {",,"}, "strs": {""}}},
		{1, map[string][]string{"ints": {"5" + commas}, "i32": {commas + "5", ""}, "strs": append(make([]string, 1000), "x")}},
	} {
		kept, data := c.kept, c.data
		var s S
		if err := NewDecoder().Decode(&s, data); err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string]reflect.Value{"ints": reflect.ValueOf(s.Ints), "i32": reflect.ValueOf(s.I32), "strs": reflect.ValueOf(s.Strs)} {
			if got.IsNil() || got.Len() != kept || got.Cap() != kept {
				t.Errorf("%s: nil %v, len %d, cap %d, want %d elements and no more room", name, got.IsNil(), got.Len(), got.Cap(), kept)
			}
		}
	}
}

// A small list that drops some of its empty items keeps the room it reserved,
// which saves paying for a copy. What it leaves unfilled is bounded as a
// growing slice's is.
func TestDecodeSmallDroppedListAllocatesOnce(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type S struct {
		Ints []int `schema:"ints"`
	}
	d := NewDecoder()
	src := map[string][]string{"ints": {"5", ""}}
	var s S
	if err := d.Decode(&s, src); err != nil || !reflect.DeepEqual(s.Ints, []int{5}) {
		t.Fatalf("decoded %v, %v; want [5]", s.Ints, err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		s = S{}
		_ = d.Decode(&s, src) //nolint:errcheck // checked above
	}); allocs != 1 {
		t.Fatalf("Decode allocated %v times per run, want 1", allocs)
	}
}

// A list that drops empty items keeps what it reserved, without a copy, in two
// cases. One is that it keeps more than half of it, however much is left
// unfilled. The other is that it leaves at most sliceBudget.
func TestDecodeDroppedItemsKeepTheirRoom(t *testing.T) {
	t.Parallel()
	type S struct {
		Ints []int   `schema:"ints"` // the native loop
		I32  []int32 `schema:"i32"`  // the reflect loop
	}
	for _, c := range []struct {
		key        string
		values     []string
		kept, room int
	}{
		// More than half kept, though 4800 and 4120 bytes are left unfilled.
		{"ints", []string{strings.Repeat("5,", 1400) + strings.Repeat(",", 599)}, 1400, 2000},
		{"i32", []string{strings.Repeat("5,", 1100) + strings.Repeat(",", 1029)}, 1100, 2130},
		// Half kept, with too little left unfilled to pay for a copy.
		{"ints", []string{"5", ""}, 1, 2},
		{"i32", []string{"5", ""}, 1, 2},
	} {
		var s S
		if err := NewDecoder().Decode(&s, map[string][]string{c.key: c.values}); err != nil {
			t.Fatal(err)
		}
		got := reflect.ValueOf(s.Ints)
		if c.key == "i32" {
			got = reflect.ValueOf(s.I32)
		}
		if got.Len() != c.kept || got.Cap() != c.room {
			t.Errorf("%s: %d with room for %d, want %d with room for %d", c.key, got.Len(), got.Cap(), c.kept, c.room)
		}
	}
}

// The copy of what a list keeps counts toward the budget. A list that fills the
// budget with its reservation and keeps one item is therefore refused, leaving
// the field as it was, and one with one item fewer fits.
func TestDecodeDroppedItemsCopyCounts(t *testing.T) {
	t.Parallel()
	type S struct {
		Ints []int   `schema:"ints"` // the native loop
		I32  []int32 `schema:"i32"`  // the reflect loop
	}
	for _, tc := range []struct {
		key string
		fit int // elements the budget holds
		get func(*S) reflect.Value
	}{
		{"ints", maxAllocBytes / int(reflect.TypeFor[int]().Size()), func(s *S) reflect.Value { return reflect.ValueOf(s.Ints) }},
		{"i32", maxAllocBytes / int(reflect.TypeFor[int32]().Size()), func(s *S) reflect.Value { return reflect.ValueOf(s.I32) }},
	} {
		one := func(n int) map[string][]string { // n items, of which only the first is kept
			return map[string][]string{tc.key: {"5" + strings.Repeat(",", n-1)}}
		}
		s := S{Ints: []int{7}, I32: []int32{7}}
		err := NewDecoder().Decode(&s, one(tc.fit))
		if want := (MultiError{tc.key: errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%s, %d items: got %v, want %v", tc.key, tc.fit, err, want)
		}
		if !reflect.DeepEqual(s, S{Ints: []int{7}, I32: []int32{7}}) {
			t.Fatalf("%s, %d items: the refused key left %+v", tc.key, tc.fit, s)
		}
		s = S{}
		if err := NewDecoder().Decode(&s, one(tc.fit-1)); err != nil {
			t.Fatalf("%s, %d items: %v", tc.key, tc.fit-1, err)
		}
		if got := tc.get(&s); got.Len() != 1 || got.Cap() != 1 || got.Index(0).Int() != 5 {
			t.Fatalf("%s, %d items: len %d, cap %d, want the one item kept", tc.key, tc.fit-1, got.Len(), got.Cap())
		}
	}
}

// Slices decoded from values share one budget. A list of a built-in type
// reserves its room in one charge, so a key refused for it takes nothing from
// the budget. What a key has allocated before it fails or is refused stays
// counted, or each failing key could allocate the budget again.
func TestDecodeValueSlicesShareTheBudget(t *testing.T) {
	t.Parallel()
	type S struct {
		A []int `schema:"a"`
		B []int `schema:"b"`
		C []int `schema:"c"`
	}
	fit := maxAllocBytes / int(reflect.TypeFor[int]().Size())
	list := func(n int) string { return strings.Repeat(",", n-1) } // n empty items
	// b asks for one element more than a left, so it is refused, and c, which fits, is not.
	keys := []string{"a", "b", "c"}
	values := []string{list(fit - 10), list(11), list(10)}
	d := NewDecoder()
	d.ZeroEmpty(true)
	var s S
	err := d.DecodeValues(&s, keys, values)
	if want := (MultiError{"b": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	if len(s.A) != fit-10 || s.B != nil || len(s.C) != 10 {
		t.Fatalf("decoded %d, %d and %d elements, want %d, none and 10", len(s.A), len(s.B), len(s.C), fit-10)
	}
	// a reserves the whole budget, then its last item does not convert: what it reserved stays
	// counted, so b finds no room left.
	s = S{}
	err = d.DecodeValues(&s, []string{"a", "b"}, []string{strings.Repeat("1,", fit-1) + "x", "1"})
	if want := (MultiError{"a": ConversionError{Key: "a", Type: reflect.TypeFor[int](), Index: 0}, "b": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	// Here a finds the comma of its second value only after it has reserved the whole budget. There
	// is no room for one more item, and what it reserved stays counted.
	s = S{}
	keys, values = append(slices.Repeat([]string{"a"}, fit), "b"), slices.Repeat([]string{"1"}, fit+1)
	values[1] = "1,1"
	err = d.DecodeValues(&s, keys, values)
	if want := (MultiError{"a": errAllocLimit, "b": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

type DefaultsDeep struct {
	X int `schema:"x,default:5"`
}

type DefaultsMid struct {
	*DefaultsDeep
}

// DefaultsOuter's defaulted embedded pointer leaves its own embedded pointer to the
// setDefaults walk, which allocates it on the way to the default behind it.
type DefaultsOuter struct {
	*DefaultsMid `schema:"mid,default:1"`
}

func TestDefaultsWalkAllocatesNestedEmbeddedPointer(t *testing.T) {
	t.Parallel()
	var s DefaultsOuter
	if err := NewDecoder().Decode(&s, map[string][]string{}); err != nil {
		t.Fatalf("got %v, want nil", err)
	}
	if s.DefaultsMid == nil || s.DefaultsDeep == nil {
		t.Fatalf("embedded pointers left nil: %+v", s.DefaultsMid)
	}
}

// The keys choose how many structs the defaults walk comes to through pointers,
// and it allocates in each of them, so that counts toward the budget as well.
// It allocates the value behind an embedded pointer that no key's path
// allocates, and the slice or pointer a default sets. On a type that points to
// itself twice it would otherwise multiply what the budget lets the keys
// allocate.
func TestDefaultsWalkCountsTowardBudget(t *testing.T) {
	t.Parallel()
	type Options struct {
		X   int `schema:"x,default:5"`
		Pad [4096]byte
	}
	type Held struct{ *Options }
	// below holds its embedded pointer a level down, which the walk allocates.
	type below struct {
		Held
		L, R *below
		Name string
	}
	// behind reaches its default through an embedded pointer the walk allocates
	// on the way. The keys pass through every struct and allocate the first.
	type behind struct {
		*Held `schema:"held,default:1"`
		L, R  *behind
		Name  string
	}
	// The structs of the last two are large, so that few keys fill the budget.
	type sliced struct {
		Tags []string `schema:"tags,default:a|b|c|d|e|f|g|h"`
		L, R *sliced
		Name string
		Pad  [4096]byte
	}
	type pointed struct {
		N    *uint64 `schema:"n,default:7"`
		L, R *pointed
		Name string
		Pad  [4096]byte
	}
	size := func(t reflect.Type) int { return int(t.Size()) }
	options := size(reflect.TypeFor[Options]())
	tests := []struct {
		dst      func() any
		made, in int    // what a key allocates for the struct it makes, and what lies in each struct beside it
		refused  string // the field the walk finds no room for
	}{
		{func() any { return new(below) }, size(reflect.TypeFor[below]()), options, "default-Options"},
		{func() any { return new(behind) }, size(reflect.TypeFor[behind]()), size(reflect.TypeFor[Held]()) + options, "default-X"},
		{func() any { return new(sliced) }, size(reflect.TypeFor[sliced]()), 8 * size(reflect.TypeFor[string]()), "default-Tags"},
		{func() any { return new(pointed) }, size(reflect.TypeFor[pointed]()), size(reflect.TypeFor[uint64]()), "default-N"},
	}
	for _, tt := range tests {
		// Each key makes one struct more, under one an earlier key made, and the
		// walk comes to them all. What it allocates in the destination itself
		// is bounded by the type, and not counted.
		fit := maxAllocBytes / (tt.made + tt.in)
		keys, values := make([]string, fit+1), make([]string, fit+1)
		for i := range keys {
			var key []byte
			for n := i + 2; n > 1; n >>= 1 {
				key = append(key, "lr"[n&1], '.')
			}
			keys[i], values[i] = string(key)+"name", "x"
		}
		d := NewDecoder()
		if err := d.DecodeValues(tt.dst(), keys[:fit], values[:fit]); err != nil {
			t.Fatalf("%T, %d keys: %v", tt.dst(), fit, err)
		}
		err := d.DecodeValues(tt.dst(), keys, values)
		if want := (MultiError{tt.refused: errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%T, %d keys: got %v, want %v", tt.dst(), fit+1, err, want)
		}
	}
}

// What the defaults walk allocates in the destination itself is bounded by its
// type, so it is not counted. Keys that fill the budget leave the destination's
// own defaults set.
func TestDefaultsWalkLeavesTheDestinationUncounted(t *testing.T) {
	t.Parallel()
	type row struct {
		X   string `schema:"x"`
		Pad [8 << 10]byte
	}
	type req struct {
		Rows  []row    `schema:"rows"`
		Words []string `schema:"words"`
		Tags  []string `schema:"tags,default:a|b"`
		Page  int      `schema:"page,default:7"`
		Limit *int     `schema:"limit,default:20"`
	}
	words := make([]string, maxAllocBytes/int(reflect.TypeFor[string]().Size()))
	for i := range words {
		words[i] = "w"
	}
	d := NewDecoder()
	for _, src := range []map[string][]string{
		{"rows.1000.x": {"v"}},
		{"words": words},
	} {
		var r req
		if err := d.Decode(&r, src); err != nil {
			t.Fatalf("%d keys: %v", len(src), err)
		}
		if !reflect.DeepEqual(r.Tags, []string{"a", "b"}) || r.Page != 7 || r.Limit == nil || *r.Limit != 20 {
			t.Fatalf("got Tags %v, Page %d, Limit %v, want the defaults", r.Tags, r.Page, r.Limit)
		}
	}
}

// The walk counts what it allocates behind pointers in every struct it comes
// to, even in those the caller put in the destination before the call. It
// cannot tell who made a struct, and one the caller filled from the same
// request with another decoder is the client's choice as much as one a key
// made. A destination the caller built so gets the budget's worth of such
// defaults and an error, with or without keys. One that needs less gets them
// all.
func TestDefaultsWalkCountsInCallersStructs(t *testing.T) {
	t.Parallel()
	type Options struct {
		X   int `schema:"x,default:5"`
		Pad [4096]byte
	}
	type Held struct{ *Options }
	type node struct {
		Held
		L, R  *node
		Name  string   `schema:"name"`
		Words []string `schema:"words"`
	}
	options := int(reflect.TypeFor[Options]().Size())
	// A tree of nodes whose options come to about bytes.
	build := func(bytes int) []*node {
		nodes := []*node{{}}
		for i := 0; len(nodes)*options < bytes; i++ {
			n := nodes[i]
			n.L, n.R = &node{}, &node{}
			nodes = append(nodes, n.L, n.R)
		}
		return nodes
	}
	defaulted := func(nodes []*node) int {
		n := 0
		for _, node := range nodes {
			if node.Options != nil && node.X == 5 {
				n++
			}
		}
		return n
	}
	d := NewDecoder()
	for _, src := range []map[string][]string{
		{},
		{"name": {"x"}, "words": {"a", "b"}, "l.r.name": {"y"}},
	} {
		// More than the budget has room for: refused, the destination's own aside.
		nodes := build(3 * maxAllocBytes / 2)
		err := d.Decode(nodes[0], src)
		if want := (MultiError{"default-Options": errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%d keys: got %v, want %v", len(src), err, want)
		}
		if got, most := defaulted(nodes), maxAllocBytes/options+1; got < most-2 || got > most {
			t.Fatalf("%d keys: %d of %d nodes got their defaults, want what the budget has room for, about %d", len(src), got, len(nodes), most)
		}

		// Half the budget: all of them.
		nodes = build(maxAllocBytes / 2)
		if err := d.Decode(nodes[0], src); err != nil {
			t.Fatalf("%d keys: %v", len(src), err)
		}
		if got := defaulted(nodes); got != len(nodes) {
			t.Fatalf("%d keys: %d of %d nodes got their defaults", len(src), got, len(nodes))
		}
	}
}

// Once the budget refuses the walk, it follows no more pointers and allocates
// nothing more in the structs it reached through one. It still sets the
// defaults that allocate nothing, there and in the destination.
func TestDefaultsWalkRefusedSetsWhatAllocatesNothing(t *testing.T) {
	t.Parallel()
	type node struct {
		L, R *node
		Name string
		Tags []string `schema:"tags,default:a|b|c|d|e|f|g|h|i|j|k|l|m|n|o|p|q|r|s|t|u|v|w|x|y|z"`
		X    int      `schema:"x,default:5"`
	}
	tags := 26 * int(reflect.TypeFor[string]().Size())
	n := 2 * maxAllocBytes / (tags + int(reflect.TypeFor[node]().Size()))
	keys, values := make([]string, n), make([]string, n)
	for i := range keys {
		var key []byte
		for j := i + 2; j > 1; j >>= 1 {
			key = append(key, "lr"[j&1], '.')
		}
		keys[i], values[i] = string(key)+"name", "x"
	}
	var root node
	err := NewDecoder().DecodeValues(&root, keys, values)
	if want := (MultiError{"default-Tags": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	if len(root.Tags) != 26 || root.X != 5 {
		t.Fatalf("destination got Tags %v and X %d, want its defaults", root.Tags, root.X)
	}
	// The struct refused its slice, and the ones the walk was in then, still
	// get X. The ones it would have come to after are left as the keys left
	// them.
	var refused, left, wrong int
	var visit func(*node)
	visit = func(p *node) {
		if p == nil {
			return
		}
		switch {
		case p.Tags == nil && p.X == 5:
			refused++
		case p.Tags == nil && p.X == 0:
			left++
		case len(p.Tags) != 26 || p.X != 5:
			wrong++
		}
		visit(p.L)
		visit(p.R)
	}
	visit(&root)
	if refused == 0 || left == 0 || wrong != 0 {
		t.Fatalf("%d structs refused with X set, %d left, %d otherwise: want some of the first two only", refused, left, wrong)
	}
}

// padText fills the budget with forty values. It unmarshals from any text.
type padText [maxAllocBytes / 40]byte

func (*padText) UnmarshalText([]byte) error { return nil }

// The value a map entry's pointer points to counts as it would behind a pointer field.
func TestDecodeCountsMapPointerValues(t *testing.T) {
	t.Parallel()
	type S struct {
		M map[string]*padText `schema:"m"`
	}
	fit := maxAllocBytes / int(reflect.TypeFor[padText]().Size())
	keys, values := make([]string, fit+1), make([]string, fit+1)
	for i := range keys {
		keys[i], values[i] = "m."+strconv.Itoa(i), "x"
	}
	d := NewDecoder()
	if err := d.DecodeValues(new(S), keys[:fit], values[:fit]); err != nil {
		t.Fatalf("%d keys: %v", fit, err)
	}
	var s S
	err := d.DecodeValues(&s, keys, values)
	if want := (MultiError{keys[fit]: errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("%d keys: got %v, want %v", fit+1, err, want)
	}
	if len(s.M) != fit {
		t.Fatalf("%d entries, want %d", len(s.M), fit)
	}
}

type TreeNode[T any] struct {
	Parent *T `schema:"parent"`
}

type Category struct {
	TreeNode[Category]
	Name string `schema:"name,default:none"`
}

type ENode struct {
	*Inner
}

type Inner struct {
	L    *ENode `schema:"l"`
	Name string `schema:"name"`
}

func TestDefaultsWalkThroughEmbeddedRecursion(t *testing.T) {
	t.Parallel()
	// Each level holds an embedded field and its promoted copy; walking both doubled the work per level.
	d := NewDecoder()
	c := new(Category)
	if err := d.Decode(c, map[string][]string{strings.Repeat("parent.", maxPathDepth-1) + "name": {"x"}}); err != nil {
		t.Fatal(err)
	}
	if c.Name != "none" || c.Parent.Name != "none" {
		t.Fatalf("defaults not set: %q, %q", c.Name, c.Parent.Name)
	}
	if err := d.Decode(new(ENode), map[string][]string{strings.Repeat("l.", maxPathDepth-1) + "name": {"x"}}); err != nil {
		t.Fatal(err)
	}
}

// Not parallel: TotalAlloc counts the allocations of every running test.
func TestDefaultsWalkOfDeepDestinationIsLinear(t *testing.T) {
	// Another decoder (JSON, say) can nest a recursive type far deeper than any key reaches.
	const depth = 4096
	c := new(Category)
	last := c
	for range depth {
		last.Parent = new(Category)
		last = last.Parent
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if err := NewDecoder().Decode(c, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 1<<20 {
		t.Fatalf("defaults walk of %d levels allocated %d bytes, want well under a megabyte", depth, got)
	}
	if last.Name != "none" {
		t.Fatalf("deepest Name = %q, want the default", last.Name)
	}
	// The deepest level a key reaches still counts as provided.
	c = new(Category)
	if err := NewDecoder().Decode(c, map[string][]string{strings.Repeat("parent.", maxPathDepth-1) + "name": {""}}); err != nil {
		t.Fatal(err)
	}
	for last = c; last.Parent != nil; last = last.Parent {
	}
	if last.Name != "" {
		t.Fatalf("deepest Name = %q, want the provided empty value", last.Name)
	}
}

func TestRequiredCheckLinearInKeyLength(t *testing.T) {
	t.Parallel()
	// Nine required keys, as a map of at most eight compares long keys by
	// length without hashing them.
	type form struct {
		A string `schema:"a,required"`
		B string `schema:"b,required"`
		C string `schema:"c,required"`
		D string `schema:"d,required"`
		E string `schema:"e,required"`
		F string `schema:"f,required"`
		G string `schema:"g,required"`
		H string `schema:"h,required"`
		I string `schema:"i,required"`
	}
	lower := strings.Repeat("x.", 1<<19) + "x"
	// The uppercase key goes through the folded pass too.
	for _, key := range []string{lower, strings.ToUpper(lower)} {
		start := time.Now()
		err := NewDecoder().Decode(new(form), map[string][]string{key: {"1"}})
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("a %d-byte key %.4q took %v to check", len(key), key, elapsed)
		}
		if err == nil {
			t.Fatalf("%.4q: want the required keys reported missing", key)
		}
	}
}

func BenchmarkHandleMultipartField(b *testing.B) {
	// Create dummy file headers for testing
	dummyFile := &multipart.FileHeader{
		Filename: "test.txt",
		Size:     4,
	}

	files := map[string][]*multipart.FileHeader{
		"f": {dummyFile},
	}

	type S struct {
		F  *multipart.FileHeader    `schema:"f,required"`
		F2 []*multipart.FileHeader  `schema:"f2,required"`
		F3 *[]*multipart.FileHeader `schema:"f3,required"`
		F4 string                   `schema:"f4,required"`
	}

	s := S{}
	rv := reflect.ValueOf(&s).Elem()

	f := rv.FieldByName("F")
	f2 := rv.FieldByName("F2")
	f3 := rv.FieldByName("F3")
	f4 := rv.FieldByName("F4")

	for b.Loop() {
		handleMultipartField(f, files["f"])
		handleMultipartField(f2, files["f"])
		handleMultipartField(f3, files["f"])
		handleMultipartField(f4, files["f"])
	}
}

func BenchmarkLargeStructDecode(b *testing.B) {
	data := map[string][]string{
		"f1":    {"Lorem"},
		"f2":    {"Ipsum"},
		"f3":    {"123"},
		"f4":    {"456"},
		"f5":    {"A", "B", "C", "D"},
		"f6":    {"10", "20", "30", "40"},
		"f7":    {"3.14159"},
		"f8":    {"true"},
		"f9.n2": {"NestedStringValue"},
	}

	decoder := NewDecoder()
	s := &LargeStructForBenchmark{}
	for b.Loop() {
		_ = decoder.Decode(s, data)
	}
}

func BenchmarkLargeStructDecodeParallel(b *testing.B) {
	data := map[string][]string{
		"f1":    {"Lorem"},
		"f2":    {"Ipsum"},
		"f3":    {"123"},
		"f4":    {"456"},
		"f5":    {"A", "B", "C", "D"},
		"f6":    {"10", "20", "30", "40"},
		"f7":    {"3.14159"},
		"f8":    {"true"},
		"f9.n2": {"NestedStringValue"},
	}

	decoder := NewDecoder()
	s := &LargeStructForBenchmark{}
	b.ResetTimer()

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = decoder.Decode(s, data)
		}
	})
}

func BenchmarkSimpleStructDecode(b *testing.B) {
	type S struct {
		A string  `schema:"a"`
		B int     `schema:"b"`
		C bool    `schema:"c"`
		D float64 `schema:"d"`
		E struct {
			F float64 `schema:"f"`
		} `schema:"e"`
	}
	s := S{}
	data := map[string][]string{
		"a":   {"abc"},
		"b":   {"123"},
		"c":   {"true"},
		"d":   {"3.14"},
		"e.f": {"3.14"},
	}
	decoder := NewDecoder()
	for b.Loop() {
		_ = decoder.Decode(&s, data)
	}
}

// referenceCheckRequired is a plain form of the required-field check: a linear
// scan of the whole source map per group and path to it, with keys compared by
// name and in any case. The real check goes by the fields that keys resolve to,
// and must agree with it on every input.
func referenceCheckRequired(c *cache, info *structInfo, src map[string][]string) map[string]bool {
	missing := map[string]bool{}
	paths := requiredPaths(c, info)
	for _, group := range info.requiredGroups {
		empty := true
	scan:
		for _, path := range paths[chainKey(group.index)] {
			for key, val := range src {
				if isEmpty(group.field.typ, val) {
					continue
				}
				if strings.EqualFold(key, path) {
					empty = false
					break scan
				}
				if _, err := c.parsePathInfo(key, info); err != nil {
					continue
				}
				if len(key) > len(path) && strings.EqualFold(key[:len(path)+1], path+".") {
					empty = false
					break scan
				}
			}
		}
		if empty {
			missing[group.key] = true
		}
	}
	return missing
}

// requiredPaths returns the paths by which names lead to each required field of
// the struct info describes, by the field's index chain. A field is reached by
// its own name and, if it is promoted, through the embedded struct's too.
func requiredPaths(c *cache, info *structInfo) map[string][]string {
	paths := map[string][]string{}
	for _, f := range info.fields {
		if info.get(f.alias) != f {
			continue // another field has the name
		}
		chain := chainKey(f.index)
		if ft := indirectType(f.typ); ft.Kind() == reflect.Struct && (ft == f.typ || f.isAnonymous) && !f.whole {
			for rest, below := range requiredPaths(c, c.get(ft)) {
				for _, path := range below {
					paths[chain+rest] = append(paths[chain+rest], f.alias+"."+path)
				}
			}
		}
		if f.isRequired {
			paths[chain] = append(paths[chain], f.alias)
		}
	}
	return paths
}

// chainKey returns a field index chain as a map key.
func chainKey(index []int) string {
	var key strings.Builder
	for _, i := range index {
		key.WriteString(strconv.Itoa(i) + ",")
	}
	return key.String()
}

// isEmpty reports whether value is empty for a field of type t. A scalar
// decodes the last value, so that one is judged, and any other type takes an
// empty string for a value.
func isEmpty(t reflect.Type, value []string) bool {
	return len(value) == 0 || getBuiltinConverter(t.Kind()) != nil && value[len(value)-1] == ""
}

func TestCheckRequiredMatchesReference(t *testing.T) {
	t.Parallel()

	type leaf struct {
		X string `schema:"x,required"`
		Y int    `schema:"y"`
	}
	type mid struct {
		L leaf   `schema:"l,required"`
		M string `schema:"m,required"`
	}
	type embedded struct {
		E string `schema:"e,required"`
	}
	type outer struct {
		embedded
		A    string   `schema:"a,required"`
		B    []string `schema:"b,required"`
		Mid  mid      `schema:"mid,required"`
		Free string   `schema:"free"`
	}
	type deep struct {
		One mid `schema:"one,required"`
		Two mid `schema:"two"`
	}

	types := []reflect.Type{
		reflect.TypeFor[leaf](), reflect.TypeFor[mid](),
		reflect.TypeFor[outer](), reflect.TypeFor[deep](),
	}

	// Every key the shapes above can be addressed by, plus lookalikes.
	keys := []string{
		"a", "b", "e", "free", "x", "y", "m", "l", "l.x", "l.y",
		"mid", "mid.m", "mid.l", "mid.l.x", "mid.l.y",
		"one", "one.m", "one.l.x", "two.m", "two.l.x",
		"ab", "midx", "l.", "one.l", "unrelated", "a.b.c",
		// other cases
		"A", "B", "Free", "X", "M", "L.X", "MID", "Mid.M", "MID.L.X", "One.L.x", "TWO.m",
	}
	values := [][]string{nil, {}, {""}, {"v"}, {"", "v"}, {"v", ""}}

	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	r := rand.New(rand.NewPCG(11, 13))
	for _, typ := range types {
		info := d.cache.get(typ)
		for range 4000 {
			src := make(map[string][]string)
			for _, k := range keys {
				switch r.IntN(4) {
				case 0:
					src[k] = values[r.IntN(len(values))]
				case 1:
					src[k] = values[len(values)-1]
				}
			}
			want := referenceCheckRequired(d.cache, info, src)
			got := map[string]bool{}
			errs, _ := errors.AsType[MultiError](d.Decode(reflect.New(typ).Interface(), src))
			for key, err := range errs {
				if _, ok := errors.AsType[EmptyFieldError](err); ok { // there are others, as for a struct that a key names
					got[key] = true
				}
			}
			if len(got) != len(want) {
				t.Fatalf("%s with %v: got missing %v, want %v", typ, src, got, want)
			}
			for key := range want {
				if !got[key] {
					t.Fatalf("%s with %v: got missing %v, want %v", typ, src, got, want)
				}
			}
		}
	}
}

// requiredFormStruct mirrors a typical form payload: a few required scalars
// plus a required nested struct, which no direct lookup can settle.
type requiredAddress struct {
	Street string `schema:"street,required"`
	City   string `schema:"city,required"`
	Zip    string `schema:"zip"`
}

type requiredFormStruct struct {
	Name    string          `schema:"name,required"`
	Email   string          `schema:"email,required"`
	Age     int             `schema:"age,required"`
	Address requiredAddress `schema:"address,required"`
	Note    string          `schema:"note"`
}

// wideRequiredSrc carries the required fields plus the unrelated parameters a
// real query string comes with.
func wideRequiredSrc() map[string][]string {
	src := map[string][]string{
		"name":           {"Grace"},
		"email":          {"grace@example.com"},
		"age":            {"85"},
		"address.street": {"1 Navy Yard"},
		"address.city":   {"Arlington"},
		"address.zip":    {"22202"},
	}
	for i := range 20 {
		src["filter"+strconv.Itoa(i)] = []string{"v" + strconv.Itoa(i)}
	}
	return src
}

func BenchmarkDecodeRequiredForm(b *testing.B) {
	src := wideRequiredSrc()
	decoder := NewDecoder()
	decoder.IgnoreUnknownKeys(true)
	s := &requiredFormStruct{}
	b.ReportAllocs()
	for b.Loop() {
		if err := decoder.Decode(s, src); err != nil {
			b.Fatal(err)
		}
	}
}

// The fallbacks for keys too long for the stack buffers, the guards that only
// an extreme MaxSize can reach, and the walk that gives up behind an
// unsettable embedded pointer are all live paths; cover them here.

// An alias longer than maxDirectKeyLen skips the fold, so a mixed-case key
// reaches the generic parser and resolves through the allocating lookup.
func TestLongAliasResolvesCaseInsensitively(t *testing.T) {
	t.Parallel()

	const long = "averyveryverylongfieldaliasthatexceedssixtyfourbytesinlengthforsure"
	if len(long) <= maxDirectKeyLen {
		t.Fatalf("alias is %d bytes, must exceed %d for this test", len(long), maxDirectKeyLen)
	}
	type S struct {
		V string `schema:"averyveryverylongfieldaliasthatexceedssixtyfourbytesinlengthforsure"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{strings.ToUpper(long): {"x"}}); err != nil {
		t.Fatal(err)
	}
	if s.V != "x" {
		t.Fatalf("V = %q, want x", s.V)
	}
}

// A prefixed key longer than the stack buffer falls back to concatenating. The
// default must still see that the request provided the field.
func TestLongPrefixedKeySuppressesDefault(t *testing.T) {
	t.Parallel()

	type inner struct {
		AVeryLongFieldNameThatHelpsPushUsPastTheBuffer string `schema:"averylongfieldnamethathelpsuspastthebuffer,default:fallback"`
	}
	type outer struct {
		AnEquallyLongNestedStructAlias inner `schema:"anequallylongnestedstructalias"`
	}
	const key = "anequallylongnestedstructalias.averylongfieldnamethathelpsuspastthebuffer"
	if len(key) <= maxDirectKeyLen {
		t.Fatalf("key is %d bytes, must exceed %d for this test", len(key), maxDirectKeyLen)
	}

	d := NewDecoder()
	var provided outer
	if err := d.Decode(&provided, map[string][]string{key: {"given"}}); err != nil {
		t.Fatal(err)
	}
	if got := provided.AnEquallyLongNestedStructAlias.AVeryLongFieldNameThatHelpsPushUsPastTheBuffer; got != "given" {
		t.Fatalf("provided value = %q, want given", got)
	}

	var absent outer
	if err := d.Decode(&absent, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if got := absent.AnEquallyLongNestedStructAlias.AVeryLongFieldNameThatHelpsPushUsPastTheBuffer; got != "fallback" {
		t.Fatalf("absent value = %q, want fallback", got)
	}
}

// growCap doubles the reservation, but maxSize+1 overflows at the extreme. The
// slice must still come out the length the indices call for, and a tracked
// slice must still get the room its charge to the budget assumes.
func TestSliceGrowthWithExtremeMaxSize(t *testing.T) {
	t.Parallel()

	type item struct {
		V string `schema:"v"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}
	d := NewDecoder()
	d.MaxSize(math.MaxInt)

	var c cart
	if err := d.Decode(&c, map[string][]string{
		"items.0.v": {"a"},
		"items.5.v": {"f"},
		"items.2.v": {"c"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != 6 {
		t.Fatalf("len = %d, want 6", len(c.Items))
	}
	if c.Items[0].V != "a" || c.Items[2].V != "c" || c.Items[5].V != "f" {
		t.Fatalf("unexpected result: %+v", c.Items)
	}
	if got := d.growCap(4, true); got != 8 {
		t.Fatalf("growCap(4, true) = %d, want room for another doubling", got)
	}
	if got := d.growCap(math.MaxInt, true); got != math.MaxInt {
		t.Fatalf("growCap(math.MaxInt, true) = %d, must not return less than the length asked for", got)
	}

	// Ascending indices are the worst case: without room for those to come each
	// one reallocates the slice, and only the element it adds is charged.
	keys, values := make([]string, 64), make([]string, 64)
	for i := range keys {
		keys[i], values[i] = "items."+strconv.Itoa(i)+".v", "x"
	}
	below := NewDecoder()
	below.MaxSize(math.MaxInt - 1)
	var want, got cart
	if err := below.DecodeValues(&want, keys, values); err != nil {
		t.Fatal(err)
	}
	if err := d.DecodeValues(&got, keys, values); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != len(keys) || cap(got.Items) != len(keys) || cap(want.Items) != len(keys) {
		t.Fatalf("len %d, cap %d, and cap %d one below math.MaxInt: want room for the last index", len(got.Items), cap(got.Items), cap(want.Items))
	}
}

// Past 256 required keys the satisfied-group bitset is allocated, as the inline
// array cannot hold it. Every key must still be reported.
func TestCheckRequiredBeyondInlineBitset(t *testing.T) {
	t.Parallel()

	const n = requiredBitWords*64 + 8
	fields := make([]reflect.StructField, 0, n)
	for i := range n {
		name := "F" + strconv.Itoa(i)
		fields = append(fields, reflect.StructField{
			Name: name,
			Type: reflect.TypeFor[string](),
			Tag:  reflect.StructTag(`schema:"f` + strconv.Itoa(i) + `,required"`),
		})
	}
	typ := reflect.StructOf(fields)

	d := NewDecoder()
	// Nothing provided: every required key is reported missing.
	dst := reflect.New(typ)
	err := d.Decode(dst.Interface(), map[string][]string{})
	multi, ok := err.(MultiError)
	if !ok {
		t.Fatalf("expected MultiError, got %#v", err)
	}
	if len(multi) != n {
		t.Fatalf("got %d missing keys, want %d", len(multi), n)
	}

	// All provided: nothing is reported.
	src := make(map[string][]string, n)
	for i := range n {
		src["f"+strconv.Itoa(i)] = []string{"v"}
	}
	dst = reflect.New(typ)
	if err := d.Decode(dst.Interface(), src); err != nil {
		t.Fatalf("expected no errors, got %v", err)
	}
	if got := dst.Elem().Field(n - 1).String(); got != "v" {
		t.Fatalf("last field = %q, want v", got)
	}
}

// A key for a required field behind an unsettable nil embedded pointer does not
// count as provided. The decoder cannot allocate the pointer and drops the key,
// so the field is missing, as it is in the destination (issue #127). The same
// holds for the key below a slice element.
func TestRequiredBehindUnsettableEmbeddedPointer(t *testing.T) {
	t.Parallel()

	type details struct {
		Number string `schema:"number,required"`
	}
	type Contact struct {
		*details
		Kind string `schema:"kind"`
	}
	type form struct {
		Contacts []Contact `schema:"contacts"`
		Kind     string    `schema:"kind"`
	}
	d := NewDecoder()

	for _, zeroEmpty := range []bool{false, true} {
		d.ZeroEmpty(zeroEmpty)
		var c Contact
		requireMissing(t, d.Decode(&c, map[string][]string{"number": {"1"}, "kind": {"home"}}), "details.number")
		if c.details != nil || c.Kind != "home" {
			t.Fatalf("ZeroEmpty %v: got %+v, want a nil embedded pointer and Kind=home", zeroEmpty, c)
		}
		requireMissing(t, d.DecodeValues(&c, []string{"number", "kind"}, []string{"1", "home"}), "details.number")

		// In a slice of structs the element is made, and its check is
		// missing alike.
		var f form
		requireMissing(t, d.Decode(&f, map[string][]string{"contacts.0.details.number": {"1"}, "contacts.0.kind": {"home"}, "kind": {"x"}}), "contacts.0.details.number")
		requireMissing(t, d.DecodeValues(&f, []string{"contacts.0.details.number", "contacts.0.kind", "kind"}, []string{"1", "home", "x"}), "contacts.0.details.number")
		if len(f.Contacts) != 1 || f.Contacts[0].details != nil || f.Contacts[0].Kind != "home" {
			t.Fatalf("ZeroEmpty %v: slice got %+v, want one element with a nil embedded pointer and Kind=home", zeroEmpty, f.Contacts)
		}
	}

	// The unexported pointer can sit below an exported one the decoder allocates.
	type wrapped struct {
		*Contact
	}
	var w wrapped
	requireMissing(t, d.Decode(&w, map[string][]string{"number": {"1"}}), "Contact.details.number")

	// An exported embedded pointer is allocated, so there the key provides
	// the field as ever.
	type ExportedDetails struct {
		Number string `schema:"number,required"`
	}
	type exported struct {
		*ExportedDetails
	}
	var e exported
	if err := d.Decode(&e, map[string][]string{"number": {"1"}}); err != nil || e.ExportedDetails == nil || e.Number != "1" {
		t.Fatalf("exported embedded pointer: got %+v, %v", e, err)
	}

	// A pointer the caller set is reachable, so the key provides the field.
	c := Contact{details: &details{}}
	if err := d.Decode(&c, map[string][]string{"number": {"7"}}); err != nil || c.Number != "7" {
		t.Fatalf("set embedded pointer: got %+v, %v", c, err)
	}
}

func TestFieldReachable(t *testing.T) {
	t.Parallel()

	type plain struct {
		V string
	}
	type hidden struct {
		*plain
	}
	type outer struct {
		Hidden *hidden
		Plain  *plain
	}
	v := reflect.ValueOf(&outer{}).Elem()
	// A nil exported pointer is allocated by the walk, so what lies below it decides.
	if fieldReachable(v, []int{0, 0, 0}, false) {
		t.Fatal("field below a nil unexported pointer reported reachable")
	}
	if !fieldReachable(v, []int{1, 0}, false) {
		t.Fatal("field below a nil exported pointer reported unreachable")
	}
	if !fieldReachable(reflect.ValueOf(1), []int{0}, false) {
		t.Fatal("a value that is no struct is left to the decode path")
	}
}

// A field promoted through an unexported embedded pointer cannot be reached.
// The pointer is nil and unsettable, so the walk stops and the key is a no-op.
func TestWalkStopsAtUnsettableEmbeddedPointer(t *testing.T) {
	t.Parallel()

	var s unreachableOuter
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	if err := d.Decode(&s, map[string][]string{
		"nested.v": {"x"},
		"visible":  {"seen"},
	}); err != nil {
		t.Fatal(err)
	}
	if s.hiddenReach != nil {
		t.Fatal("unexported embedded pointer must stay nil")
	}
	if s.Visible != "seen" {
		t.Fatalf("Visible = %q, want seen", s.Visible)
	}
}

type reachInner struct {
	V string `schema:"v"`
}

type hiddenReach struct {
	Nested reachInner `schema:"nested"`
}

type unreachableOuter struct {
	*hiddenReach
	Visible string `schema:"visible"`
}

// A typical listing request. Pagination and sorting fields carry defaults, a
// nested filter struct carries its own, and the request supplies only some.
type defaultsPage struct {
	Size  int    `schema:"size,default:20"`
	Sort  string `schema:"sort,default:created"`
	Order string `schema:"order,default:desc"`
}

type defaultsRequest struct {
	Query   string       `schema:"q"`
	Page    defaultsPage `schema:"page"`
	Verbose bool         `schema:"verbose,default:false"`
	Limit   int          `schema:"limit,default:100"`
	Tags    []string     `schema:"tags,default:a|b"`
}

// Defaults are resolved once per struct type, so what each Decode hands out
// must still be its own. A slice default mutated by one caller must not turn up
// in the next result, and a pointer default must be a fresh pointee. A nested
// struct's defaults must respect the keys provided under its prefix.
func TestDefaultsAreFreshPerDecode(t *testing.T) {
	t.Parallel()

	d := NewDecoder()
	src := map[string][]string{"q": {"shoes"}, "page.size": {"50"}, "limit": {"10"}}

	var first defaultsRequest
	if err := d.Decode(&first, src); err != nil {
		t.Fatal(err)
	}
	want := defaultsRequest{
		Query: "shoes", Page: defaultsPage{Size: 50, Sort: "created", Order: "desc"},
		Limit: 10, Tags: []string{"a", "b"},
	}
	if first.Query != want.Query || first.Page != want.Page || first.Limit != want.Limit ||
		first.Verbose || len(first.Tags) != 2 || first.Tags[0] != "a" || first.Tags[1] != "b" {
		t.Fatalf("first decode = %+v, want %+v", first, want)
	}

	// Scribble over everything the first decode handed out.
	first.Tags[0], first.Tags[1] = "x", "y"
	first.Tags = append(first.Tags, "z")

	var second defaultsRequest
	if err := d.Decode(&second, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if len(second.Tags) != 2 || second.Tags[0] != "a" || second.Tags[1] != "b" {
		t.Fatalf("second decode saw the first caller's edits: %v", second.Tags)
	}
	if &second.Tags[0] == &first.Tags[0] {
		t.Fatal("decoded slices share a backing array")
	}
	if second.Page != (defaultsPage{Size: 20, Sort: "created", Order: "desc"}) || second.Limit != 100 {
		t.Fatalf("second decode = %+v", second)
	}

	type ptrs struct {
		N *int    `schema:"n,default:7"`
		S *string `schema:"s,default:hi"`
	}
	var p1, p2 ptrs
	for _, p := range []*ptrs{&p1, &p2} {
		if err := d.Decode(p, map[string][]string{}); err != nil {
			t.Fatal(err)
		}
	}
	if p1.N == p2.N || p1.S == p2.S {
		t.Fatal("pointer defaults share a pointee")
	}
	*p1.N, *p1.S = 99, "changed"
	var p3 ptrs
	if err := d.Decode(&p3, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if *p3.N != 7 || *p3.S != "hi" {
		t.Fatalf("pointer default saw the first caller's edits: %d %q", *p3.N, *p3.S)
	}
}

// A wide request struct in which only two fields carry defaults. The walk must
// not pay for the twenty-odd plain fields around them.
type defaultsWide struct {
	F01, F02, F03, F04, F05, F06, F07, F08 string `schema:"f01"`
	F09, F10, F11, F12, F13, F14, F15, F16 string `schema:"f09"`
	F17, F18, F19, F20, F21, F22, F23, F24 int    `schema:"f17"`
	Size                                   int    `schema:"size,default:20"`
	Sort                                   string `schema:"sort,default:created"`
}

func BenchmarkDecodeWithDefaultsWide(b *testing.B) {
	src := map[string][]string{"f01": {"a"}, "f09": {"b"}, "f17": {"3"}}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var r defaultsWide
		if err := d.Decode(&r, src); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeWithDefaults(b *testing.B) {
	src := map[string][]string{
		"q":         {"shoes"},
		"page.size": {"50"},
		"limit":     {"10"},
	}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var r defaultsRequest
		if err := d.Decode(&r, src); err != nil {
			b.Fatal(err)
		}
	}
}

type embeddedPaging struct {
	Page  int `schema:"page,default:1"`
	Limit int `schema:"limit,default:50"`
}

type embeddedDefaultsRequest struct {
	embeddedPaging
	Q string `schema:"q"`
}

func BenchmarkDecodeEmbeddedDefaults(b *testing.B) {
	src := map[string][]string{"q": {"shoes"}, "page": {"0"}}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var r embeddedDefaultsRequest
		if err := d.Decode(&r, src); err != nil {
			b.Fatal(err)
		}
	}
}

type pointerDefaultsNode struct {
	V    int                  `schema:"v,default:1"`
	Next *pointerDefaultsNode `schema:"next"`
}

func BenchmarkDecodePointerDefaults(b *testing.B) {
	src := map[string][]string{"next.next.v": {"0"}}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var r pointerDefaultsNode
		if err := d.Decode(&r, src); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTimeDurationDecoding(b *testing.B) {
	type DurationStruct struct {
		Timeout time.Duration `schema:"timeout"`
	}

	// Sample input for decoding
	input := map[string][]string{
		"timeout": {"2s"},
	}

	decoder := NewDecoder()
	decoder.RegisterConverter(time.Duration(0), func(s string) reflect.Value {
		d, _ := time.ParseDuration(s)
		return reflect.ValueOf(d)
	})

	var ds DurationStruct
	for b.Loop() {
		_ = decoder.Decode(&ds, input)
	}
}

func TestConversionErrorError(t *testing.T) {
	t.Parallel()
	e := ConversionError{Key: "f", Index: -1}
	if got := e.Error(); got != "schema: error converting value for \"f\"" {
		t.Errorf("unexpected message %q", got)
	}
	e = ConversionError{Key: "f", Index: 2, Err: errors.New("boom")}
	msg := e.Error()
	if !strings.Contains(msg, "index 2 of \"f\"") || !strings.Contains(msg, "boom") {
		t.Errorf("unexpected message %q", msg)
	}
}

// The error messages are assembled by concatenation. Quoting, index rendering
// and the wrapped-error suffix all have to be byte-identical to what
// fmt.Sprintf gives.
func TestErrorMessagesMatchSprintf(t *testing.T) {
	t.Parallel()
	keys := []string{"", "f", "a.b.0.c", `we"ird`, "tab\there", "ünïcøde", "a\x00b"}
	indices := []int{-1, 0, 1, 9, 99, 100, 1234567}
	errs := []error{nil, errors.New("boom"), errors.New("")}

	for _, key := range keys {
		for _, idx := range indices {
			for _, inner := range errs {
				want := ""
				if idx < 0 {
					want = fmt.Sprintf("schema: error converting value for %q", key)
				} else {
					want = fmt.Sprintf("schema: error converting value for index %d of %q", idx, key)
				}
				if inner != nil {
					want = fmt.Sprintf("%s. Details: %s", want, inner)
				}
				if got := (ConversionError{Key: key, Index: idx, Err: inner}).Error(); got != want {
					t.Fatalf("ConversionError(%q, %d, %v) = %q, want %q", key, idx, inner, got, want)
				}
			}
		}
		if got, want := (UnknownKeyError{Key: key}).Error(), fmt.Sprintf("schema: invalid path %q", key); got != want {
			t.Fatalf("UnknownKeyError(%q) = %q, want %q", key, got, want)
		}
		if got, want := (EmptyFieldError{Key: key}).Error(), fmt.Sprintf("%v is empty", key); got != want {
			t.Fatalf("EmptyFieldError(%q) = %q, want %q", key, got, want)
		}
	}

	// MultiError reports the count of the errors it does not render.
	me := MultiError{}
	for i := range 130 {
		me[strconv.Itoa(i)] = errors.New("only")
		got := me.Error()
		switch n := len(me); n {
		case 1:
			if got != "only" {
				t.Fatalf("MultiError(1) = %q, want %q", got, "only")
			}
		case 2:
			if got != "only (and 1 other error)" {
				t.Fatalf("MultiError(2) = %q", got)
			}
		default:
			if want := fmt.Sprintf("%s (and %d other errors)", "only", n-1); got != want {
				t.Fatalf("MultiError(%d) = %q, want %q", n, got, want)
			}
		}
	}
	if got := (MultiError{}).Error(); got != "(0 errors)" {
		t.Fatalf("MultiError(0) = %q", got)
	}
}

type sliceValue []byte

func (sliceValue) UnmarshalText([]byte) error { return nil }

type valueUM string

func (valueUM) UnmarshalText([]byte) error { return nil }

type ptrUM string

func (*ptrUM) UnmarshalText([]byte) error { return nil }

type elemUM struct{}

func (*elemUM) UnmarshalText([]byte) error { return nil }

func TestIsTextUnmarshaler(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		val   any
		check func(t *testing.T, u unmarshaler)
	}{
		{"value", valueUM(""), func(t *testing.T, u unmarshaler) {
			if !u.IsValid || u.IsPtr {
				t.Fatalf("wrong flags: %+v", u)
			}
		}},
		{"ptr", ptrUM(""), func(t *testing.T, u unmarshaler) {
			if !u.IsValid || !u.IsPtr {
				t.Fatalf("wrong flags: %+v", u)
			}
		}},
		{"sliceValue", sliceValue{}, func(t *testing.T, u unmarshaler) {
			if !u.IsValid {
				t.Fatalf("not valid")
			}
		}},
		{"sliceElemPtr", []*elemUM{}, func(t *testing.T, u unmarshaler) {
			if !u.IsValid || !u.IsSliceElement || !u.IsSliceElementPtr {
				t.Fatalf("wrong flags: %+v", u)
			}
		}},
		{"invalid", 42, func(t *testing.T, u unmarshaler) {
			if u.IsValid {
				t.Fatalf("expected invalid")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.check(t, isTextUnmarshaler(reflect.ValueOf(c.val)))
		})
	}
}

func TestHandleMultipartFieldAdditional(t *testing.T) {
	t.Parallel()
	fh1 := &multipart.FileHeader{Filename: "f1"}
	fh2 := &multipart.FileHeader{Filename: "f2"}

	var a *multipart.FileHeader
	if !handleMultipartField(reflect.ValueOf(&a).Elem(), []*multipart.FileHeader{fh1}) || a != fh1 {
		t.Errorf("single header not set")
	}

	var b []*multipart.FileHeader
	if !handleMultipartField(reflect.ValueOf(&b).Elem(), []*multipart.FileHeader{fh1, fh2}) || len(b) != 2 || b[1] != fh2 {
		t.Errorf("slice headers not set")
	}

	var c *[]*multipart.FileHeader
	if !handleMultipartField(reflect.ValueOf(&c).Elem(), []*multipart.FileHeader{fh1}) || c == nil || len(*c) != 1 || (*c)[0] != fh1 {
		t.Errorf("pointer slice not set")
	}

	var d *multipart.FileHeader
	if !handleMultipartField(reflect.ValueOf(&d).Elem(), nil) || d != nil {
		t.Errorf("empty files not handled")
	}

	x := 0
	if handleMultipartField(reflect.ValueOf(&x).Elem(), []*multipart.FileHeader{fh1}) {
		t.Errorf("non multipart field handled")
	}
}

type unsupported struct {
	C complex64 `schema:"c"`
}

type textErr struct{}

func (*textErr) UnmarshalText([]byte) error { return errors.New("bad") }

type withSlice struct {
	A []struct {
		B int `schema:"b"`
	} `schema:"a"`
}

type withText struct {
	T textErr `schema:"t"`
}

type valueErrUM string

func (valueErrUM) UnmarshalText([]byte) error { return errors.New("bad") }

type sliceUM struct{}

func (*sliceUM) UnmarshalText([]byte) error { return errors.New("bad") }

type panicType int

func TestDecodeErrors(t *testing.T) {
	t.Parallel()
	t.Run("invalid pointer", func(t *testing.T) {
		t.Parallel()
		var s unsupported
		if err := NewDecoder().Decode(s, nil); err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("panic converter", func(t *testing.T) {
		t.Parallel()
		dec := NewDecoder()
		dec.RegisterConverter(panicType(0), func(string) reflect.Value { panic("boom") })
		var target struct {
			P panicType `schema:"p"`
		}
		if err := dec.Decode(&target, map[string][]string{"p": {"x"}}); err == nil {
			t.Fatalf("expected panic error")
		}
	})

	t.Run("panic error converter", func(t *testing.T) {
		t.Parallel()
		dec := NewDecoder()
		dec.RegisterConverter(panicType(0), func(string) reflect.Value { panic(errors.New("x")) })
		var target struct {
			P panicType `schema:"p"`
		}
		if err := dec.Decode(&target, map[string][]string{"p": {"x"}}); err == nil {
			t.Fatalf("expected panic error")
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		t.Parallel()
		var u unsupported
		if err := NewDecoder().Decode(&u, map[string][]string{"c": {"1"}}); err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("text unmarshaler error", func(t *testing.T) {
		t.Parallel()
		var w withText
		err := NewDecoder().Decode(&w, map[string][]string{"t": {"x"}})
		if err == nil {
			t.Fatalf("expected error")
		}
		if _, ok := err.(MultiError)["t"].(ConversionError); !ok {
			t.Fatalf("wrong error type: %v", err)
		}
	})

	t.Run("index larger", func(t *testing.T) {
		t.Parallel()
		dec := NewDecoder()
		dec.MaxSize(0)
		var s withSlice
		err := dec.Decode(&s, map[string][]string{"a.1.b": {"5"}})
		if err == nil || !strings.Contains(err.(MultiError)["a.1.b"].Error(), "maxSize") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("slice converter missing", func(t *testing.T) {
		t.Parallel()
		var s struct {
			C []complex64 `schema:"c"`
		}
		if err := NewDecoder().Decode(&s, map[string][]string{"c": {"1"}}); err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("slice textunmarshal error", func(t *testing.T) {
		t.Parallel()
		var s struct {
			S []sliceUM `schema:"s"`
		}
		if err := NewDecoder().Decode(&s, map[string][]string{"s": {"a"}}); err == nil {
			t.Fatalf("expected error")
		}
	})

	t.Run("value unmarshal error", func(t *testing.T) {
		t.Parallel()
		var s struct {
			V valueErrUM `schema:"v"`
		}
		if err := NewDecoder().Decode(&s, map[string][]string{"v": {"a"}}); err == nil {
			t.Fatalf("expected error")
		}
	})
}

func TestDecodeMultipartFiles(t *testing.T) {
	type payload struct {
		Single   *multipart.FileHeader    `schema:"single"`
		Multiple []*multipart.FileHeader  `schema:"multi"`
		PtrSlice *[]*multipart.FileHeader `schema:"ptr"`
	}

	fh1 := &multipart.FileHeader{Filename: "a"}
	fh2 := &multipart.FileHeader{Filename: "b"}

	src := map[string][]string{}
	files := map[string][]*multipart.FileHeader{
		"single": {fh1},
		"multi":  {fh1, fh2},
		"ptr":    {fh2},
	}

	var p payload
	if err := NewDecoder().Decode(&p, src, files); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Single != fh1 {
		t.Fatalf("single not set")
	}
	if len(p.Multiple) != 2 || p.Multiple[0] != fh1 || p.Multiple[1] != fh2 {
		t.Fatalf("multi not set")
	}
	if p.PtrSlice == nil || len(*p.PtrSlice) != 1 || (*p.PtrSlice)[0] != fh2 {
		t.Fatalf("ptr slice not set")
	}
}

func TestDecodeSliceTextUnmarshalerError(t *testing.T) {
	type target struct {
		B []rudeBool `schema:"b"`
	}

	var s target
	if err := NewDecoder().Decode(&s, map[string][]string{"b": {"maybe"}}); err == nil {
		t.Fatalf("expected error")
	}
}

func TestDecodeCommaSeparatedZeroEmpty(t *testing.T) {
	type target struct {
		N []int `schema:"n"`
	}
	dec := NewDecoder()
	dec.ZeroEmpty(true)
	var s target
	if err := dec.Decode(&s, map[string][]string{"n": {"1,,2"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(s.N, []int{1, 0, 2}) {
		t.Fatalf("unexpected slice: %v", s.N)
	}
}

func TestDecodeCommaSeparatedPointerSlice(t *testing.T) {
	type target struct {
		N []*int `schema:"n"`
	}
	var s target
	if err := NewDecoder().Decode(&s, map[string][]string{"n": {"1,2"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(s.N) != 2 || *s.N[0] != 1 || *s.N[1] != 2 {
		t.Fatalf("unexpected values: %v %v", s.N[0], s.N[1])
	}
}

// Without ZeroEmpty, empty items leave an empty slice in place of the old one, as for []int.
func TestDecodePointerSliceOfEmptyItems(t *testing.T) {
	t.Parallel()

	type target struct {
		N []*int `schema:"n"`
	}
	for _, value := range []string{"", ",,"} {
		s := target{N: []*int{new(int)}}
		if err := NewDecoder().Decode(&s, map[string][]string{"n": {value}}); err != nil || s.N == nil || len(s.N) != 0 {
			t.Fatalf("%q: got %v and %v, want an empty slice", value, err, s.N)
		}
	}
}

// Not parallel: TotalAlloc counts the allocations of every running test.
func TestDecodeCommaListOfPointersAllocatesPerItem(t *testing.T) {
	type target struct {
		Ints []int  `schema:"ints"`
		Ptrs []*int `schema:"ptrs"`
	}
	// A power of two plus one, the worst case for the doubling, and few enough that
	// both slices stay within the per-call budget.
	const items = 1<<18 + 1
	value := strings.Repeat(",", items-1)
	d := NewDecoder()
	d.ZeroEmpty(true)
	decode := func(key string) (allocated uint64) {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		var s target
		if err := d.Decode(&s, map[string][]string{key: {value}}); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if n := len(s.Ints) + len(s.Ptrs); n != items {
			t.Fatalf("%s: decoded %d items, want %d", key, n, items)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	ints := decode("ints")
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	ptrs := decode("ptrs")
	runtime.GC()
	runtime.ReadMemStats(&after)
	// Freed by that collection, value would offset a leak of a byte per item.
	runtime.KeepAlive(value)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	// []int is sized up front; the pointers' slice doubles toward its bound, which costs up to three times as much.
	if ptrs > 4*ints {
		t.Fatalf("a list of %d items allocated %d bytes into []*int, %d into []int", items, ptrs, ints)
	}
	// An eighth of the []*int array: the array itself, the one it last outgrew or a buffer of a
	// word per item would each keep eight times as much.
	if retained > int64(items)*int64(reflect.TypeFor[*int]().Size())/8 {
		t.Fatalf("decoding into []*int kept %d bytes after the call", retained)
	}
}

func TestDecodeSliceReplacesPreviousValues(t *testing.T) {
	type target struct {
		N []int `schema:"n"`
	}

	dec := NewDecoder()
	var s target

	if err := dec.Decode(&s, map[string][]string{"n": {"1,2,3,4,5,6,7,8,9"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(s.N, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatalf("unexpected initial slice: %v", s.N)
	}

	if err := dec.Decode(&s, map[string][]string{"n": {"4"}}); err != nil {
		t.Fatalf("unexpected error on second decode: %v", err)
	}
	if !reflect.DeepEqual(s.N, []int{4}) {
		t.Fatalf("unexpected slice after second decode: %v", s.N)
	}
}

func TestDecodeCommaSeparatedAliasSliceError(t *testing.T) {
	type target struct {
		A []IntAlias `schema:"a"`
	}

	var s target
	if err := NewDecoder().Decode(&s, map[string][]string{"a": {"1,a"}}); err == nil {
		t.Fatalf("expected error")
	}
}

func TestDecodeSliceErrorLeavesPooledBufferReusable(t *testing.T) {
	type target struct {
		N []int `schema:"n"`
	}

	dec := NewDecoder()
	var s target

	err := dec.Decode(&s, map[string][]string{"n": {"1,nope"}})
	if err == nil {
		t.Fatal("expected error")
	}
	multi, ok := err.(MultiError)
	if !ok {
		t.Fatalf("unexpected error type: %T", err)
	}
	if _, ok := multi["n"].(ConversionError); !ok {
		t.Fatalf("unexpected field error: %v", multi["n"])
	}
	if strings.Contains(err.Error(), "panic") {
		t.Fatalf("unexpected panic-style error: %v", err)
	}

	if err := dec.Decode(&s, map[string][]string{"n": {"2,3"}}); err != nil {
		t.Fatalf("unexpected error after failed decode: %v", err)
	}
	if !reflect.DeepEqual(s.N, []int{2, 3}) {
		t.Fatalf("unexpected slice after retry: %v", s.N)
	}
}

func TestDecodeTextUnmarshalerSliceReplacesPreviousValues(t *testing.T) {
	type target struct {
		B []rudeBool `schema:"b"`
	}

	dec := NewDecoder()
	var s target

	if err := dec.Decode(&s, map[string][]string{"b": {"Yup", "Nope", "Yup", "Nope", "Yup", "Nope", "Yup", "Nope", "Yup"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(s.B, []rudeBool{true, false, true, false, true, false, true, false, true}) {
		t.Fatalf("unexpected initial slice: %v", s.B)
	}

	if err := dec.Decode(&s, map[string][]string{"b": {"Nope"}}); err != nil {
		t.Fatalf("unexpected error on second decode: %v", err)
	}
	if !reflect.DeepEqual(s.B, []rudeBool{false}) {
		t.Fatalf("unexpected slice after second decode: %v", s.B)
	}
}

// Malformed path keys must all surface as invalid-path or unknown-key errors.
// The keys cover the parser's error branches, including the SWAR word-scan
// hitting a separator at the segment start.
func TestDecodeMalformedPathKeys(t *testing.T) {
	type Inner struct {
		V string `schema:"v"`
	}
	type S struct {
		A     string  `schema:"a"`
		Items []Inner `schema:"items"`
	}
	for _, key := range []string{
		"",             // empty key
		".a",           // leading separator
		"a.",           // trailing separator
		"a..b",         // empty middle segment
		"..abcdefghij", // leading separator, long enough for the word scan
		"items.",       // slice index missing
		"items.x.v",    // slice index not a number
		"items.0.",     // trailing separator after index
		"a.b",          // path continues past a scalar field
		"nope",         // unknown field
	} {
		var s S
		err := NewDecoder().Decode(&s, map[string][]string{key: {"x"}})
		if err == nil {
			t.Errorf("key %q: expected error, got nil", key)
			continue
		}
		me, ok := err.(MultiError)
		if !ok {
			t.Errorf("key %q: expected MultiError, got %T %v", key, err, err)
			continue
		}
		if _, ok := me[key].(UnknownKeyError); !ok {
			t.Errorf("key %q: expected UnknownKeyError, got %v", key, me[key])
		}
	}
	// With unknown keys ignored, the same keys must decode to no error.
	for _, key := range []string{"", ".a", "a..b", "items.x.v"} {
		var s S
		dec := NewDecoder()
		dec.IgnoreUnknownKeys(true)
		if err := dec.Decode(&s, map[string][]string{key: {"x"}}); err != nil {
			t.Errorf("key %q with IgnoreUnknownKeys: unexpected error %v", key, err)
		}
	}
}

// Pointer-element slices exercise the pooled decode path: comma splitting,
// empty values with and without ZeroEmpty, and conversion errors.
func TestDecodePointerElemSlices(t *testing.T) {
	type S struct {
		P []*int `schema:"p"`
	}

	deref := func(ps []*int) []int {
		out := make([]int, len(ps))
		for i, p := range ps {
			if p != nil {
				out[i] = *p
			} else {
				out[i] = -999
			}
		}
		return out
	}

	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{"p": {"1", "2,3", "4"}}); err != nil {
		t.Fatal(err)
	}
	if got := deref(s.P); !reflect.DeepEqual(got, []int{1, 2, 3, 4}) {
		t.Errorf("expected [1 2 3 4], got %v", got)
	}

	s = S{}
	if err := NewDecoder().Decode(&s, map[string][]string{"p": {"", "5"}}); err != nil {
		t.Fatal(err)
	}
	if got := deref(s.P); !reflect.DeepEqual(got, []int{5}) {
		t.Errorf("expected [5], got %v", got)
	}

	// ZeroEmpty with pointer elements produces nil elements for empty items
	// (this used to panic with "int is not assignable to *int").
	s = S{}
	dec := NewDecoder()
	dec.ZeroEmpty(true)
	if err := dec.Decode(&s, map[string][]string{"p": {"", "6,,7"}}); err != nil {
		t.Fatal(err)
	}
	if len(s.P) != 4 || s.P[0] != nil || *s.P[1] != 6 || s.P[2] != nil || *s.P[3] != 7 {
		t.Errorf("unexpected zeroEmpty result: %v", deref(s.P))
	}

	for _, vals := range [][]string{{"x"}, {"1,x"}} {
		s = S{}
		err := NewDecoder().Decode(&s, map[string][]string{"p": vals})
		me, ok := err.(MultiError)
		if !ok {
			t.Errorf("values %v: expected MultiError, got %v", vals, err)
			continue
		}
		if _, ok := me["p"].(ConversionError); !ok {
			t.Errorf("values %v: expected ConversionError, got %v", vals, me["p"])
		}
	}
}

// Custom converters on slice element types route through the pooled path,
// including the comma-split fallback and its error cases.
func TestDecodeCustomConverterElemSlice(t *testing.T) {
	type CV string
	type S struct {
		C []CV `schema:"c"`
	}
	dec := NewDecoder()
	dec.RegisterConverter(CV(""), func(v string) reflect.Value {
		if v == "bad" || strings.Contains(v, ",") {
			return reflect.Value{}
		}
		// Returns the underlying kind, exercising the Convert-to-element
		// branch of the pooled slice path.
		return reflect.ValueOf("cv:" + v)
	})

	var s S
	if err := dec.Decode(&s, map[string][]string{"c": {"a", "b,c"}}); err != nil {
		t.Fatal(err)
	}
	if len(s.C) != 3 || s.C[0] != "cv:a" || s.C[1] != "cv:b" || s.C[2] != "cv:c" {
		t.Errorf("unexpected result: %+v", s.C)
	}

	s = S{}
	err := dec.Decode(&s, map[string][]string{"c": {"bad"}})
	if err == nil {
		t.Error("expected error for whole bad value")
	}

	s = S{}
	err = dec.Decode(&s, map[string][]string{"c": {"a,bad,c"}})
	if err == nil {
		t.Error("expected error for bad comma item")
	}
}

func TestHandleMultipartFieldNonMultipart(t *testing.T) {
	// Pointer fields that are not multipart shapes must fall through.
	type S struct {
		P *[]int
	}
	v := reflect.ValueOf(&S{}).Elem().Field(0)
	files := []*multipart.FileHeader{{Filename: "f"}}
	if handleMultipartField(v, files) {
		t.Error("expected false for *[]int field")
	}
	if handleMultipartField(reflect.ValueOf(&S{}).Elem(), files) {
		t.Error("expected false for struct field")
	}
}

func TestIsMultipartFieldShapes(t *testing.T) {
	cases := []struct {
		typ  reflect.Type
		want bool
	}{
		{reflect.TypeFor[*multipart.FileHeader](), true},
		{reflect.TypeFor[[]*multipart.FileHeader](), true},
		{reflect.TypeFor[*[]*multipart.FileHeader](), true},
		{reflect.TypeFor[multipart.FileHeader](), false},
		{reflect.TypeFor[int](), false},
		{reflect.TypeFor[*int](), false},
		{reflect.TypeFor[[]int](), false},
	}
	for _, c := range cases {
		if got := isMultipartField(c.typ); got != c.want {
			t.Errorf("isMultipartField(%v) = %v, want %v", c.typ, got, c.want)
		}
	}
}

func TestAppendErrorNil(t *testing.T) {
	m := MultiError{"a": errors.New("a")}
	if got := appendError(m, "b", nil); len(got) != 1 {
		t.Errorf("nil error must not be appended: %v", got)
	}
	if got := appendError(nil, "b", nil); got != nil {
		t.Errorf("nil error on nil map must return nil, got %v", got)
	}
}

// Struct fields containing arrays of pointers must be walked during cache
// building without dropping the surrounding struct's other fields.
func TestArrayOfPointersFieldWalk(t *testing.T) {
	type S struct {
		A [2]*int `schema:"a"`
		B string  `schema:"b"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{"b": {"ok"}}); err != nil {
		t.Fatal(err)
	}
	if s.B != "ok" {
		t.Errorf("expected ok, got %q", s.B)
	}
}

// Reconfiguring a decoder concurrently with Decode must never latch stale
// metadata. Once SetAliasTag returns, later decodes observe the new tag.
func TestDecoderReconfigureDuringDecode(t *testing.T) {
	type T1 struct {
		A string `schema:"schemaname" url:"urlname"`
	}
	for i := range 300 {
		d := NewDecoder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			var dst T1
			_ = d.Decode(&dst, map[string][]string{"schemaname": {"x"}})
		}()
		d.SetAliasTag("url")
		<-done

		var dst T1
		if err := d.Decode(&dst, map[string][]string{"urlname": {"y"}}); err != nil {
			t.Fatalf("iteration %d: decode after SetAliasTag failed: %v", i, err)
		}
		if dst.A != "y" {
			t.Fatalf("iteration %d: stale metadata: %+v", i, dst)
		}
	}
}

// Concurrent decodes of the same fresh path exercise the parse cache's
// lost-race insertion path. Results must be identical either way.
func TestConcurrentSamePathDecode(t *testing.T) {
	type S struct {
		A string `schema:"a"`
		B int    `schema:"b"`
	}
	for range 50 {
		d := NewDecoder()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				var s S
				if err := d.Decode(&s, map[string][]string{"a": {"x"}, "b": {"7"}}); err != nil {
					t.Errorf("decode failed: %v", err)
				} else if s.A != "x" || s.B != 7 {
					t.Errorf("wrong result: %+v", s)
				}
			})
		}
		wg.Wait()
	}
}

// Unexported embedded pointers are not settable. Decoding must skip them
// instead of panicking, and sibling fields must still decode.
func TestUnexportedEmbeddedPointerSkipped(t *testing.T) {
	type inner struct {
		X string `schema:"x"`
	}
	type outer struct {
		*inner
		A string `schema:"a"`
	}
	var o outer
	if err := NewDecoder().Decode(&o, map[string][]string{"a": {"ok"}}); err != nil {
		t.Fatal(err)
	}
	if o.A != "ok" {
		t.Errorf("sibling field not decoded: %+v", o)
	}
	if o.inner != nil {
		t.Errorf("unsettable embedded pointer unexpectedly allocated")
	}

	// Keys targeting fields promoted through the unsettable pointer are skipped
	// silently once the path parses, as the field exists in the metadata.
	// Default unknown-key behavior is used deliberately. If "x" ever fell out
	// of the metadata, Decode would return an UnknownKeyError here.
	var o2 outer
	dec := NewDecoder()
	if err := dec.Decode(&o2, map[string][]string{"x": {"v"}, "a": {"ok"}}); err != nil {
		t.Fatal(err)
	}
	if o2.A != "ok" {
		t.Errorf("sibling field not decoded: %+v", o2)
	}

	// Defaults walks must also skip unreachable chains.
	type outerDefaults struct {
		*inner
		B string `schema:"b,default:zz"`
	}
	var o3 outerDefaults
	if err := NewDecoder().Decode(&o3, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if o3.B != "zz" {
		t.Errorf("default not applied: %+v", o3)
	}
}

// Registering converters concurrently with decoding must be safe and take
// effect once registration returns.
func TestDecoderRegisterConverterDuringDecode(t *testing.T) {
	type CV string
	type S struct {
		C CV     `schema:"c"`
		A string `schema:"a"`
	}
	conv := func(v string) reflect.Value { return reflect.ValueOf(CV("conv:" + v)) }
	for i := range 200 {
		d := NewDecoder()
		done := make(chan error, 1)
		go func() {
			var s S
			done <- d.Decode(&s, map[string][]string{"a": {"x"}})
		}()
		d.RegisterConverter(CV(""), conv)
		if err := <-done; err != nil {
			t.Fatalf("iteration %d: concurrent decode failed: %v", i, err)
		}

		var s S
		if err := d.Decode(&s, map[string][]string{"c": {"v"}, "a": {"x"}}); err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		if s.C != "conv:v" {
			t.Fatalf("iteration %d: converter not effective: %+v", i, s)
		}
	}
}

// Decoding with a nil src map and multipart files used to panic before the
// recovery handler was installed, crashing the caller.
func TestDecodeNilSrcWithMultipartFiles(t *testing.T) {
	type S struct {
		F *multipart.FileHeader `schema:"f"`
	}
	var s S
	files := map[string][]*multipart.FileHeader{"f": {{Filename: "x"}}}
	if err := NewDecoder().Decode(&s, nil, files); err != nil {
		t.Fatal(err)
	}
	if s.F == nil || s.F.Filename != "x" {
		t.Errorf("file not decoded: %+v", s.F)
	}

	// Plain nil src still decodes to nothing without error.
	type P struct {
		A string `schema:"a"`
	}
	var p P
	if err := NewDecoder().Decode(&p, nil); err != nil {
		t.Fatal(err)
	}
}

type namedIntElem int

type myStr string

// Slices of pointers to named builtin types must decode without panicking. The
// converter yields the underlying kind, which must be converted to the named
// element type before being stored into the *Named pointer.
func TestDecodeNamedPointerElemSlice(t *testing.T) {
	type S struct {
		P  []*namedIntElem `schema:"p"`
		PS []*myStr        `schema:"ps"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{
		"p":  {"1", "2,3"},
		"ps": {"a", "b"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(s.P) != 3 || *s.P[0] != 1 || *s.P[1] != 2 || *s.P[2] != 3 {
		got := make([]namedIntElem, len(s.P))
		for i, p := range s.P {
			got[i] = *p
		}
		t.Errorf("[]*namedIntElem: expected [1 2 3], got %v", got)
	}
	if len(s.PS) != 2 || *s.PS[0] != "a" || *s.PS[1] != "b" {
		t.Errorf("[]*myStr: unexpected result %v", s.PS)
	}
}

// A required int16 or uint field submitted empty must be reported empty
// (isEmpty must cover every builtin kind the decoder accepts).
func TestRequiredInt16AndUintEmpty(t *testing.T) {
	type S struct {
		A int16  `schema:"a,required"`
		B uint   `schema:"b,required"`
		C string `schema:"c,required"`
	}
	err := NewDecoder().Decode(&S{}, map[string][]string{
		"a": {""},
		"b": {""},
		"c": {""},
	})
	me, ok := err.(MultiError)
	if !ok {
		t.Fatalf("expected MultiError, got %T %v", err, err)
	}
	for _, key := range []string{"a", "b", "c"} {
		if _, ok := me[key].(EmptyFieldError); !ok {
			t.Errorf("required field %q empty value not reported: %v", key, me[key])
		}
	}
}

type (
	dfRole  string
	dfLevel int
	dfFlag  bool
	dfRatio float64
)

// dfLevelPtr is a named pointer type. *int does not convert to it, so the
// default must be built as a *dfLevel, which is assignable, and not converted
// from a base-kind pointer.
type dfLevelPtr *dfLevel

// Defaults on named types (scalar, pointer-to-named, and named-element slice)
// must be applied without a panic. The builtin converters return the underlying
// kind, which must be converted to the named target before Set or Append.
func TestDefaultsOnNamedTypes(t *testing.T) {
	type S struct {
		R  dfRole     `schema:"r,default:admin"`
		L  dfLevel    `schema:"l,default:7"`
		F  dfFlag     `schema:"f,default:true"`
		X  dfRatio    `schema:"x,default:1.5"`
		P  *dfLevel   `schema:"p,default:9"`
		NP dfLevelPtr `schema:"np,default:12"`
		SL []dfLevel  `schema:"sl,default:1|2|3"`
		SS []dfRole   `schema:"ss,default:a|b"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{}); err != nil {
		t.Fatalf("decode with named-type defaults failed: %v", err)
	}
	if s.R != "admin" {
		t.Errorf("R: got %q want admin", s.R)
	}
	if s.L != 7 {
		t.Errorf("L: got %d want 7", s.L)
	}
	if s.F != true {
		t.Errorf("F: got %v want true", s.F)
	}
	if s.X != 1.5 {
		t.Errorf("X: got %v want 1.5", s.X)
	}
	if s.P == nil || *s.P != 9 {
		t.Errorf("P: got %v want *9", s.P)
	}
	if s.NP == nil || *s.NP != 12 {
		t.Errorf("NP (named pointer type): got %v want *12", s.NP)
	}
	if len(s.SL) != 3 || s.SL[0] != 1 || s.SL[1] != 2 || s.SL[2] != 3 {
		t.Errorf("SL: got %v want [1 2 3]", s.SL)
	}
	if len(s.SS) != 2 || s.SS[0] != "a" || s.SS[1] != "b" {
		t.Errorf("SS: got %v want [a b]", s.SS)
	}
}

// Decode must not mutate the caller's src map when multipart files are passed.
// File keys are merged into an internal copy, and a value the caller gave under
// the same key stays intact in the caller's map.
func TestDecodeDoesNotMutateCallerSrc(t *testing.T) {
	type S struct {
		F *multipart.FileHeader `schema:"f"`
		A string                `schema:"a"`
	}
	src := map[string][]string{"a": {"x"}, "f": {"caller-value"}}
	files := map[string][]*multipart.FileHeader{"f": {{Filename: "fn"}}}

	var s S
	if err := NewDecoder().Decode(&s, src, files); err != nil {
		t.Fatal(err)
	}
	if s.F == nil || s.F.Filename != "fn" {
		t.Errorf("file not decoded: %+v", s.F)
	}
	if s.A != "x" {
		t.Errorf("sibling not decoded: %+v", s)
	}
	if len(src) != 2 {
		t.Errorf("caller src gained/lost keys: %v", src)
	}
	if got := src["f"]; len(got) != 1 || got[0] != "caller-value" {
		t.Errorf("caller src value overwritten: %v", src["f"])
	}

	// File-only keys must not appear in the caller's map either.
	src2 := map[string][]string{"a": {"y"}}
	files2 := map[string][]*multipart.FileHeader{"g": {{Filename: "gn"}}}
	type S2 struct {
		G *multipart.FileHeader `schema:"g"`
		A string                `schema:"a"`
	}
	var s2 S2
	if err := NewDecoder().Decode(&s2, src2, files2); err != nil {
		t.Fatal(err)
	}
	if s2.G == nil || s2.G.Filename != "gn" {
		t.Errorf("file not decoded: %+v", s2.G)
	}
	if _, ok := src2["g"]; ok || len(src2) != 1 {
		t.Errorf("caller src mutated with file key: %v", src2)
	}
}

func TestDecodeMapFields(t *testing.T) {
	t.Parallel()

	type Filter struct {
		Attributes map[string]string   `schema:"attributes"`
		Tags       map[string][]string `schema:"tags"`
		Limits     map[string]int      `schema:"limits"`
		Untouched  map[string]string   `schema:"untouched"`
	}
	var f Filter
	err := NewDecoder().Decode(&f, map[string][]string{
		"attributes.Colour": {"red"},
		"ATTRIBUTES.size":   {"m"},
		"attributes.a.b":    {"dotted"},
		"tags.x":            {"1", "2"},
		"limits.max":        {"10"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The field prefix matches case-insensitively, like any field; the key is
	// kept exactly as sent, and everything after the prefix is the key.
	wantAttributes := map[string]string{"Colour": "red", "size": "m", "a.b": "dotted"}
	if !reflect.DeepEqual(f.Attributes, wantAttributes) {
		t.Errorf("Attributes = %v, want %v", f.Attributes, wantAttributes)
	}
	if want := map[string][]string{"x": {"1", "2"}}; !reflect.DeepEqual(f.Tags, want) {
		t.Errorf("Tags = %v, want %v", f.Tags, want)
	}
	if want := map[string]int{"max": 10}; !reflect.DeepEqual(f.Limits, want) {
		t.Errorf("Limits = %v, want %v", f.Limits, want)
	}
	if f.Untouched != nil {
		t.Errorf("Untouched = %v, want nil", f.Untouched)
	}
}

func TestDecodeMapFieldLastValueWins(t *testing.T) {
	t.Parallel()

	var s struct {
		Attributes map[string]string `schema:"attributes"`
		Name       string            `schema:"name"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{
		"attributes.colour": {"a", "b"},
		"name":              {"a", "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The same rule as a scalar field.
	if s.Attributes["colour"] != "b" || s.Name != "b" {
		t.Fatalf("got attributes.colour=%q name=%q, want both %q", s.Attributes["colour"], s.Name, "b")
	}
}

func TestDecodeMapFieldAddsToExistingMap(t *testing.T) {
	t.Parallel()

	s := struct {
		Attributes map[string]string `schema:"attributes"`
	}{Attributes: map[string]string{"kept": "1", "replaced": "1"}}
	err := NewDecoder().Decode(&s, map[string][]string{"attributes.replaced": {"2"}, "attributes.added": {"3"}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"kept": "1", "replaced": "2", "added": "3"}
	if !reflect.DeepEqual(s.Attributes, want) {
		t.Fatalf("Attributes = %v, want %v", s.Attributes, want)
	}
}

func TestDecodeMapFieldConversionError(t *testing.T) {
	t.Parallel()

	var s struct {
		Limits map[string]int `schema:"limits"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{"limits.max": {"ten"}})
	var errs MultiError
	if !errors.As(err, &errs) {
		t.Fatalf("got %v, want a MultiError", err)
	}
	var conv ConversionError
	if !errors.As(errs["limits.max"], &conv) || conv.Type != reflect.TypeFor[int]() {
		t.Fatalf("got %#v, want a ConversionError for an int at limits.max", errs["limits.max"])
	}
	if s.Limits != nil {
		t.Fatalf("Limits = %v, want nil: a value that failed to convert adds no entry", s.Limits)
	}
}

func TestDecodeMapFieldKeyRequired(t *testing.T) {
	t.Parallel()

	var s struct {
		Attributes map[string]string `schema:"attributes"`
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(false)
	for _, key := range []string{"attributes", "attributes."} {
		err := d.Decode(&s, map[string][]string{key: {"x"}})
		var errs MultiError
		if !errors.As(err, &errs) {
			t.Fatalf("%q: got %v, want a MultiError", key, err)
		}
		if _, ok := errs[key].(UnknownKeyError); !ok {
			t.Fatalf("%q: got %v, want an UnknownKeyError: a map field needs a key", key, errs[key])
		}
	}
}

func TestDecodeMapFieldNested(t *testing.T) {
	t.Parallel()

	type Item struct {
		Attributes map[string]string `schema:"attributes"`
	}
	type Inner struct {
		Attributes map[string]string `schema:"attributes"`
	}
	var s struct {
		Inner    Inner  `schema:"inner"`
		InnerPtr *Inner `schema:"innerptr"`
		Items    []Item `schema:"items"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{
		"inner.attributes.a":    {"1"},
		"innerptr.attributes.b": {"2"},
		"items.1.attributes.c":  {"3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Inner.Attributes["a"] != "1" || s.InnerPtr.Attributes["b"] != "2" || s.Items[1].Attributes["c"] != "3" {
		t.Fatalf("got %+v", s)
	}
}

type mapValueUnmarshaler string

func (u *mapValueUnmarshaler) UnmarshalText(text []byte) error {
	*u = mapValueUnmarshaler(strings.ToUpper(string(text)))
	return nil
}

func TestDecodeMapFieldValueKinds(t *testing.T) {
	t.Parallel()

	type Custom struct{ V string }
	type Key string
	var s struct {
		Pointers    map[string]*int                `schema:"pointers"`
		Times       map[string]time.Time           `schema:"times"`
		Unmarshaled map[string]mapValueUnmarshaler `schema:"unmarshaled"`
		Converted   map[string]Custom              `schema:"converted"`
		ConvSlices  map[string][]Custom            `schema:"convslices"`
		NamedKeys   map[Key]string                 `schema:"named"`
	}
	d := NewDecoder()
	d.RegisterConverter(Custom{}, func(s string) reflect.Value { return reflect.ValueOf(Custom{V: s}) })
	err := d.Decode(&s, map[string][]string{
		"pointers.a":    {"7"},
		"times.t":       {"2026-10-09T10:00:00Z"},
		"unmarshaled.u": {"abc"},
		"converted.c":   {"x"},
		"convslices.s":  {"y", "z"},
		"named.k":       {"v"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Pointers["a"]; p == nil || *p != 7 {
		t.Errorf("Pointers = %v", s.Pointers)
	}
	if got := s.Times["t"]; !got.Equal(time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("Times = %v", s.Times)
	}
	if s.Unmarshaled["u"] != "ABC" {
		t.Errorf("Unmarshaled = %v", s.Unmarshaled)
	}
	if s.Converted["c"] != (Custom{V: "x"}) {
		t.Errorf("Converted = %v", s.Converted)
	}
	if want := []Custom{{V: "y"}, {V: "z"}}; !reflect.DeepEqual(s.ConvSlices["s"], want) {
		t.Errorf("ConvSlices = %v", s.ConvSlices)
	}
	if s.NamedKeys["k"] != "v" {
		t.Errorf("NamedKeys = %v", s.NamedKeys)
	}
}

func TestDecodeMapFieldUnsupportedIgnored(t *testing.T) {
	t.Parallel()

	type Nested struct{ V string }
	var s struct {
		IntKeys map[int]string               `schema:"intkeys"`
		Structs map[string]Nested            `schema:"structs"`
		Maps    map[string]map[string]string `schema:"maps"`
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(false)
	err := d.Decode(&s, map[string][]string{"intkeys.1": {"x"}, "structs.a": {"x"}, "maps.a.b": {"x"}})
	var errs MultiError
	if !errors.As(err, &errs) || len(errs) != 3 {
		t.Fatalf("got %v, want an unknown key error for each field", err)
	}
	for key, e := range errs {
		if _, ok := e.(UnknownKeyError); !ok {
			t.Errorf("%s: got %v, want an UnknownKeyError", key, e)
		}
	}
}

func TestDecodeMapFieldDetachesKey(t *testing.T) {
	t.Parallel()

	var s struct {
		Attributes map[string]string `schema:"attributes"`
	}
	buf := []byte("attributes.colour")
	key := utils.UnsafeString(buf)
	if err := NewDecoder().Decode(&s, map[string][]string{key: {"red"}}); err != nil {
		t.Fatal(err)
	}
	copy(buf, "attributes.xxxxxx") // simulate fasthttp reusing the key's bytes
	if s.Attributes["colour"] != "red" {
		t.Fatalf("Attributes = %v; the map key must not alias the source key", s.Attributes)
	}
}

func TestDecodeMapFieldEmptyValue(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]string   `schema:"attributes"`
		Tags       map[string][]string `schema:"tags"`
	}
	src := map[string][]string{"attributes.kept": {""}, "attributes.added": {""}, "tags.x": {""}}

	// As with a plain string field, an empty value is ignored.
	s := S{Attributes: map[string]string{"kept": "1"}}
	if err := NewDecoder().Decode(&s, src); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"kept": "1"}; !reflect.DeepEqual(s.Attributes, want) {
		t.Errorf("Attributes = %v, want %v", s.Attributes, want)
	}
	// As with a slice field, a slice value is replaced with an empty one.
	if want := map[string][]string{"x": {}}; !reflect.DeepEqual(s.Tags, want) {
		t.Errorf("Tags = %#v, want %#v", s.Tags, want)
	}

	var nilMap S
	if err := NewDecoder().Decode(&nilMap, map[string][]string{"attributes.added": {""}}); err != nil {
		t.Fatal(err)
	}
	if nilMap.Attributes != nil {
		t.Errorf("Attributes = %v, want nil: an ignored value allocates no map", nilMap.Attributes)
	}

	// With ZeroEmpty, an empty value sets the zero value, as for a field.
	d := NewDecoder()
	d.ZeroEmpty(true)
	zeroed := S{Attributes: map[string]string{"kept": "1"}}
	if err := d.Decode(&zeroed, src); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"kept": "", "added": ""}; !reflect.DeepEqual(zeroed.Attributes, want) {
		t.Errorf("Attributes = %v, want %v", zeroed.Attributes, want)
	}
}

type mapBatchItem struct{ V string }

type mapBatch []mapBatchItem

func (b *mapBatch) UnmarshalText(text []byte) error {
	for v := range strings.SplitSeq(string(text), ",") {
		*b = append(*b, mapBatchItem{V: v})
	}
	return nil
}

func TestDecodeMapFieldSliceTextUnmarshaler(t *testing.T) {
	t.Parallel()

	var s struct {
		Batches map[string]mapBatch `schema:"batches"`
	}
	if err := NewDecoder().Decode(&s, map[string][]string{"batches.b": {"x,y"}}); err != nil {
		t.Fatal(err)
	}
	if want := (mapBatch{{V: "x"}, {V: "y"}}); !reflect.DeepEqual(s.Batches["b"], want) {
		t.Fatalf("Batches = %v, want b: %v", s.Batches, want)
	}
}

func TestDecodeMapFieldRequired(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]string `schema:"attributes,required"`
	}
	d := NewDecoder()
	var s S
	if err := d.Decode(&s, map[string][]string{"attributes.colour": {"red"}}); err != nil {
		t.Fatalf("a key under the map field should satisfy required: %v", err)
	}
	var missing S
	err := d.Decode(&missing, map[string][]string{})
	var errs MultiError
	if !errors.As(err, &errs) {
		t.Fatalf("got %v, want a MultiError", err)
	}
	if _, ok := errs["attributes"].(EmptyFieldError); !ok {
		t.Fatalf("got %v, want an EmptyFieldError for attributes", errs["attributes"])
	}
}

func TestDecodeMapFieldRequiredEmptyValue(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]string `schema:"attributes,required"`
	}
	// An empty value is ignored, so it does not satisfy required.
	var s S
	err := NewDecoder().Decode(&s, map[string][]string{"attributes.colour": {""}})
	var errs MultiError
	if !errors.As(err, &errs) {
		t.Fatalf("got %v, want a MultiError", err)
	}
	if _, ok := errs["attributes"].(EmptyFieldError); !ok {
		t.Fatalf("got %v, want an EmptyFieldError for attributes", errs["attributes"])
	}
	if s.Attributes != nil {
		t.Fatalf("Attributes = %v, want nil", s.Attributes)
	}
}

func TestDecodeRequiredConvertedMapEmptyValue(t *testing.T) {
	t.Parallel()

	// A map with a converter of its own is decoded as a whole from its key,
	// so an empty value is still a provided value, as on main.
	type S struct {
		M map[string]string `schema:"m,required"`
	}
	d := NewDecoder()
	d.RegisterConverter(map[string]string{}, func(s string) reflect.Value {
		return reflect.ValueOf(map[string]string{"raw": s})
	})
	var s S
	if err := d.Decode(&s, map[string][]string{"m": {""}}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"raw": ""}; !reflect.DeepEqual(s.M, want) {
		t.Fatalf("M = %v, want %v", s.M, want)
	}
}

type textMap map[string]string

func (m *textMap) UnmarshalText(text []byte) error {
	*m = textMap{"raw": string(text)}
	return nil
}

func TestDecodeTextUnmarshalerMap(t *testing.T) {
	t.Parallel()

	// A map type that implements encoding.TextUnmarshaler is decoded as a
	// whole from its own key, not entry by entry.
	type S struct {
		M textMap  `schema:"m,required"`
		P *textMap `schema:"p"`
	}
	var s S
	if err := NewDecoder().Decode(&s, map[string][]string{"m": {"x"}, "p": {"y"}}); err != nil {
		t.Fatal(err)
	}
	if want := (textMap{"raw": "x"}); !reflect.DeepEqual(s.M, want) {
		t.Fatalf("M = %v, want %v", s.M, want)
	}
	if s.P == nil || !reflect.DeepEqual(*s.P, textMap{"raw": "y"}) {
		t.Fatalf("P = %v, want &%v", s.P, textMap{"raw": "y"})
	}

	var empty S
	if err := NewDecoder().Decode(&empty, map[string][]string{"m": {""}}); err != nil {
		t.Fatal(err)
	}
	if want := (textMap{"raw": ""}); !reflect.DeepEqual(empty.M, want) {
		t.Fatalf("M = %v, want %v", empty.M, want)
	}
}

// A slice of a map type that unmarshals itself is decoded element by element, as a slice of any
// other type that unmarshals itself is.
func TestDecodeSliceOfTextUnmarshalerMaps(t *testing.T) {
	t.Parallel()
	var s struct {
		M []textMap  `schema:"m"`
		P []*textMap `schema:"p"`
	}
	if err := NewDecoder().Decode(&s, map[string][]string{"m": {"a", "b"}, "p": {"c"}}); err != nil {
		t.Fatal(err)
	}
	if want := []textMap{{"raw": "a"}, {"raw": "b"}}; !reflect.DeepEqual(s.M, want) {
		t.Errorf("M = %v, want %v", s.M, want)
	}
	if len(s.P) != 1 || !reflect.DeepEqual(*s.P[0], textMap{"raw": "c"}) {
		t.Errorf("P = %v, want one map holding c", s.P)
	}
}

type mapConvItem struct{ V string }

func TestDecodeMapFieldWholeValueConverter(t *testing.T) {
	t.Parallel()

	var s struct {
		Lists map[string][]mapConvItem `schema:"lists"`
	}
	d := NewDecoder()
	// A converter for the slice type itself, but none for its element type.
	d.RegisterConverter([]mapConvItem{}, func(value string) reflect.Value {
		var items []mapConvItem
		for v := range strings.SplitSeq(value, ",") {
			items = append(items, mapConvItem{V: v})
		}
		return reflect.ValueOf(items)
	})
	if err := d.Decode(&s, map[string][]string{"lists.a": {"x,y"}}); err != nil {
		t.Fatal(err)
	}
	if want := []mapConvItem{{V: "x"}, {V: "y"}}; !reflect.DeepEqual(s.Lists["a"], want) {
		t.Fatalf("Lists = %v, want a: %v", s.Lists, want)
	}
}

func TestDecodeMapFieldStringConverter(t *testing.T) {
	var s struct {
		M map[string]string `schema:"m"`
	}
	d := NewDecoder()
	d.RegisterConverter("", func(v string) reflect.Value { return reflect.ValueOf(strings.ToUpper(v)) })
	if err := d.Decode(&s, map[string][]string{"m.a": {"x"}, "m.b": {"y"}}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a": "X", "b": "Y"}; !reflect.DeepEqual(s.M, want) {
		t.Errorf("got %v, want %v", s.M, want)
	}
}

func TestDecodeValuesMapField(t *testing.T) {
	t.Parallel()

	var s struct {
		Attributes map[string]string `schema:"attributes"`
	}
	err := NewDecoder().DecodeValues(&s, []string{"attributes.a", "attributes.b"}, []string{"1", "2"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a": "1", "b": "2"}; !reflect.DeepEqual(s.Attributes, want) {
		t.Fatalf("Attributes = %v, want %v", s.Attributes, want)
	}
}

func BenchmarkMapFieldDecode(b *testing.B) {
	type Filter struct {
		Attributes map[string]string `schema:"attributes"`
		Limits     map[string]int    `schema:"limits"`
		Name       string            `schema:"name"`
	}
	data := map[string][]string{
		"attributes.colour": {"red"},
		"attributes.size":   {"m"},
		"limits.max":        {"10"},
		"name":              {"n"},
	}
	decoder := NewDecoder()
	for b.Loop() {
		var f Filter
		if err := decoder.Decode(&f, data); err != nil {
			b.Fatal(err)
		}
	}
}

// hexID mirrors a 16-byte ID such as uuid.UUID. hex.Decode writes the bytes it
// decodes before an invalid one, and a short value leaves the remaining bytes
// as they were. The type therefore shows both what a failed call left behind
// and whether the receiver started out zero.
type hexID [16]byte

func (id *hexID) UnmarshalText(text []byte) error {
	if hex.DecodedLen(len(text)) > len(id) {
		return errors.New("too long")
	}
	_, err := hex.Decode(id[:], text)
	return err
}

func TestDecodeTextUnmarshalerFieldStartsFromZero(t *testing.T) {
	t.Parallel()

	type S struct {
		ID  hexID  `schema:"id"`
		Ptr *hexID `schema:"ptr"`
	}
	full := hexID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	prefilled := hexID{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	for _, tc := range []struct {
		name    string
		start   hexID
		in      string
		want    hexID
		wantErr error
	}{
		{"zero field", hexID{}, "0102030405060708090a0b0c0d0e0f10", full, nil},
		{"zero field, short value", hexID{}, "02", hexID{0x02}, nil},
		{"prefilled field, short value", prefilled, "02", hexID{0x02}, nil},
		{"zero field, failing after a partial write", hexID{}, "01zz", hexID{}, hex.InvalidByteError('z')},
		{"prefilled field, failing after a partial write", prefilled, "01zz", prefilled, hex.InvalidByteError('z')},
	} {
		s := S{ID: tc.start}
		err := NewDecoder().Decode(&s, map[string][]string{"id": {tc.in}})
		if s.ID != tc.want {
			t.Errorf("%s: ID = %x, want %x", tc.name, s.ID, tc.want)
		}
		if tc.wantErr == nil {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		var me MultiError
		if !errors.As(err, &me) {
			t.Errorf("%s: err = %v, want a MultiError", tc.name, err)
			continue
		}
		want := ConversionError{Key: "id", Type: reflect.TypeFor[hexID](), Index: -1, Err: tc.wantErr}
		if got, ok := me["id"].(ConversionError); !ok || got != want {
			t.Errorf("%s: me[id] = %#v, want %#v", tc.name, me["id"], want)
		}
	}

	var p S
	if err := NewDecoder().Decode(&p, map[string][]string{"ptr": {"02"}}); err != nil {
		t.Fatal(err)
	}
	if p.Ptr == nil || *p.Ptr != (hexID{0x02}) {
		t.Fatalf("Ptr = %v, want &%x", p.Ptr, hexID{0x02})
	}
	shared := prefilled
	p.Ptr = &shared
	if err := NewDecoder().Decode(&p, map[string][]string{"ptr": {"02"}}); err != nil {
		t.Fatal(err)
	}
	if shared != (hexID{0x02}) {
		t.Fatalf("pointee = %x, want %x", shared, hexID{0x02})
	}
}

// TestDecodeTextUnmarshalerFieldAllocatesOnlyTheText pins that a zero field
// whose pointer implements encoding.TextUnmarshaler is decoded in place. The
// only allocation left is the []byte copy of the value.
func TestDecodeTextUnmarshalerFieldAllocatesOnlyTheText(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type S struct {
		ID hexID `schema:"id"`
	}
	d := NewDecoder()
	keys := []string{"id"}
	values := []string{"0102030405060708090a0b0c0d0e0f10"}
	var s S
	if err := d.DecodeValues(&s, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		s = S{}
		_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // checked above
	}); allocs != 1 {
		t.Fatalf("DecodeValues allocated %v times per run, want 1", allocs)
	}
}

func BenchmarkUnmarshalerFieldDecode(b *testing.B) {
	type S struct {
		ID hexID `schema:"id"`
	}
	data := map[string][]string{"id": {"0102030405060708090a0b0c0d0e0f10"}}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUnmarshalerSliceDecode(b *testing.B) {
	type S struct {
		Flags []rudeBool `schema:"flags"`
	}
	data := map[string][]string{"flags": {"Yup", "Nope", "Yup", "Yup", "Nope", "Yup"}}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// The same values into pointer elements.
func BenchmarkUnmarshalerPointerSliceDecode(b *testing.B) {
	type S struct {
		Flags []*rudeBool `schema:"flags"`
	}
	data := map[string][]string{"flags": {"Yup", "Nope", "Yup", "Yup", "Nope", "Yup"}}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// Keys that name no field, with and without a separator, under IgnoreUnknownKeys.
func BenchmarkUnknownKeysDecode(b *testing.B) {
	type S struct {
		Name string `schema:"name"`
		Age  int    `schema:"age"`
	}
	data := map[string][]string{
		"name":       {"n"},
		"age":        {"3"},
		"utm.source": {"x"},
		"filter.a.b": {"y"},
		"trace":      {"z"},
	}
	decoder := NewDecoder()
	decoder.IgnoreUnknownKeys(true)
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkIgnoredKeysDecode decodes the map of a request's headers, of which a
// few name fields, into structs with and without a slice of structs.
func BenchmarkIgnoredKeysDecode(b *testing.B) {
	type flat struct {
		UserAgent string `schema:"User-Agent"`
		RequestID string `schema:"X-Request-Id"`
	}
	type nested struct {
		UserAgent string `schema:"User-Agent"`
		RequestID string `schema:"X-Request-Id"`
		Lines     []flat `schema:"lines"`
	}
	data := make(map[string][]string)
	for _, key := range []string{
		"Host", "User-Agent", "Accept", "Accept-Encoding", "Accept-Language", "Connection", "Cache-Control",
		"Cookie", "Referer", "X-Request-Id", "X-Forwarded-For", "X-Forwarded-Proto", "X-Real-Ip",
	} {
		data[key] = []string{"value"}
	}
	run := func(name string, fresh func() any) {
		b.Run(name, func(b *testing.B) {
			decoder := NewDecoder()
			decoder.IgnoreUnknownKeys(true)
			b.ReportAllocs()
			for b.Loop() {
				if err := decoder.Decode(fresh(), data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	run("flat", func() any { return &flat{} })
	run("nested", func() any { return &nested{} })
}

func BenchmarkMapFieldManyEntriesDecode(b *testing.B) {
	type S struct {
		Attributes map[string]string `schema:"attributes"`
	}
	data := make(map[string][]string, 16)
	for i := range 16 {
		data["attributes.key"+strconv.Itoa(i)] = []string{"value" + strconv.Itoa(i)}
	}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// Comma separated lists, as in ?ids=1,2,3.
func BenchmarkCommaListDecode(b *testing.B) {
	type S struct {
		IDs  []int     `schema:"ids"`
		Tags []string  `schema:"tags"`
		Fs   []float64 `schema:"fs"`
	}
	ids := make([]string, 48)
	fs := make([]string, 24)
	for i := range ids {
		ids[i] = strconv.Itoa(i * 7)
	}
	for i := range fs {
		fs[i] = strconv.Itoa(i) + ".5"
	}
	data := map[string][]string{
		"ids":  {strings.Join(ids, ",")},
		"tags": {"a,b,c,d,e,f,g,h"},
		"fs":   {strings.Join(fs, ",")},
	}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// Comma separated lists into element types the native slice path does not cover.
func BenchmarkCommaListNamedDecode(b *testing.B) {
	type S struct {
		A []int32  `schema:"a"`
		B []uint16 `schema:"b"`
	}
	a := make([]string, 40)
	for i := range a {
		a[i] = strconv.Itoa(i * 11)
	}
	data := map[string][]string{"a": {strings.Join(a, ",")}, "b": {strings.Join(a[:20], ",")}}
	decoder := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// Slices whose elements round-trip through a reflect.Value: pointers in a comma
// list, and a type with a converter. strs holds pointers too, but has no comma,
// so its strings are set in place.
func BenchmarkBoxedSliceDecode(b *testing.B) {
	type S struct {
		Ptrs  []*int        `schema:"ptrs"`
		Strs  []*string     `schema:"strs"`
		Convs []convECustom `schema:"convs"`
	}
	data := map[string][]string{
		"ptrs":  {"1", "22", "333", "4,5,6,7"},
		"strs":  {"a", "b", "c"},
		"convs": {"10", "20", "30,40"},
	}
	decoder := NewDecoder()
	decoder.RegisterConverter(convECustom(0), func(s string) reflect.Value {
		n, err := strconv.Atoi(s)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(convECustom(n))
	})
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// The same struct decoded with and without an unrelated converter registered.
func benchConverterLookup(b *testing.B, register bool) {
	type Inner struct {
		V string `schema:"v"`
	}
	type S struct {
		A *int     `schema:"a"`
		B *string  `schema:"b"`
		C []string `schema:"c"`
		D []int    `schema:"d"`
		E Inner    `schema:"e"`
		F *bool    `schema:"f"`
	}
	data := map[string][]string{
		"a": {"1"}, "b": {"x"}, "c": {"p", "q"}, "d": {"1", "2"}, "e.v": {"z"}, "f": {"true"},
	}
	decoder := NewDecoder()
	if register {
		decoder.RegisterConverter(struct{ unrelated int }{}, func(string) reflect.Value { return reflect.Value{} })
	}
	b.ReportAllocs()
	for b.Loop() {
		var s S
		if err := decoder.Decode(&s, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkConverterLookupNone(b *testing.B)       { benchConverterLookup(b, false) }
func BenchmarkConverterLookupRegistered(b *testing.B) { benchConverterLookup(b, true) }

// A registered converter's type as a field, a slice and a slice of pointers.
type benchConvPayload struct {
	Many    []convECustom  `schema:"many"`
	ManyPtr []*convECustom `schema:"manyptr"`
	One     convECustom    `schema:"one"`
}

var benchConvData = map[string][]string{"one": {"1"}, "many": {"2", "3"}, "manyptr": {"4"}}

func benchRegisteredConverter(b *testing.B, decoder *Decoder) {
	b.Helper()
	b.ReportAllocs()
	for b.Loop() {
		var s benchConvPayload
		if err := decoder.Decode(&s, benchConvData); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRegisteredConverter(b *testing.B) {
	decoder := NewDecoder()
	decoder.RegisterConverter(convECustom(0), func(s string) reflect.Value {
		n, err := strconv.Atoi(s)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(convECustom(n))
	})
	benchRegisteredConverter(b, decoder)
}

func BenchmarkRegisteredConverterE(b *testing.B) {
	decoder := NewDecoder()
	decoder.RegisterConverterE(convECustom(0), parseConvECustom)
	benchRegisteredConverter(b, decoder)
}

// A map field promoted from an embedded struct is reached by its own alias and
// through the embedded field's, each by a path of its own.
func TestDecodeMapFieldEmbedded(t *testing.T) {
	t.Parallel()

	type Base struct {
		Attributes map[string]string `schema:"attributes"`
	}
	type ByValue struct {
		Base
		Name string `schema:"name"`
	}
	type ByPointer struct {
		*Base
		Name string `schema:"name"`
	}
	want := map[string]string{"a": "1", "b": "2"}
	src := map[string][]string{"attributes.a": {"1"}, "Base.attributes.b": {"2"}, "name": {"n"}}

	var v ByValue
	if err := NewDecoder().Decode(&v, src); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v.Attributes, want) || v.Name != "n" {
		t.Errorf("by value: %+v", v)
	}

	var p ByPointer
	if err := NewDecoder().Decode(&p, src); err != nil {
		t.Fatal(err)
	}
	if p.Base == nil || !reflect.DeepEqual(p.Attributes, want) || p.Name != "n" {
		t.Errorf("by pointer: %+v", p)
	}
}

// What follows a map field's alias is its key as sent. An alias alone is no
// entry.
func TestDecodeMapFieldKeyForms(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]string `schema:"attributes"`
	}
	for _, tc := range []struct {
		key  string
		want map[string]string // nil: the key is rejected
	}{
		{"attributes.a", map[string]string{"a": "v"}},
		{"ATTRIBUTES.A", map[string]string{"A": "v"}},
		{"Attributes.a.b.c", map[string]string{"a.b.c": "v"}},
		{"attributes..", map[string]string{".": "v"}},
		{"attributes.a b", map[string]string{"a b": "v"}},
		{"attributes.é", map[string]string{"é": "v"}},
		{"attributes.", nil},
		{"attributes", nil},
		{".a", nil},
		{"attribute.a", nil},
	} {
		var s S
		err := NewDecoder().Decode(&s, map[string][]string{tc.key: {"v"}})
		if tc.want == nil {
			if err == nil || s.Attributes != nil {
				t.Errorf("%q: err = %v, Attributes = %v; want an error and no map", tc.key, err, s.Attributes)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(s.Attributes, tc.want) {
			t.Errorf("%q: Attributes = %v, err = %v; want %v", tc.key, s.Attributes, err, tc.want)
		}
	}
}

// Entries are built in pooled values, and nothing of one may show in another,
// be it its value, a pointer it allocated or a failed entry. Many rounds vary
// the order.
func TestDecodeMapFieldEntriesDoNotCarryOver(t *testing.T) {
	t.Parallel()

	type S struct {
		Ptrs  map[string]*int     `schema:"ptrs"`
		Lists map[string][]string `schema:"lists"`
		Nums  map[string]int      `schema:"nums"`
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		src := map[string][]string{
			"ptrs.a": {"1"}, "ptrs.b": {""}, "ptrs.c": {"3"},
			"lists.x": {"p", "q"}, "lists.y": {""}, "lists.z": {"r"},
			"nums.ok": {"5"}, "nums.empty": {""}, "nums.bad": {"abc"},
		}
		var first S
		firstErr := d.Decode(&first, src)
		var me MultiError
		if !errors.As(firstErr, &me) || len(me) != 1 || me["nums.bad"] == nil {
			t.Fatalf("zeroEmpty=%v: err = %v, want only nums.bad to fail", zeroEmpty, firstErr)
		}
		for round := range 200 {
			var s S
			err := d.Decode(&s, src)
			if !reflect.DeepEqual(err, firstErr) || !reflect.DeepEqual(s, first) {
				t.Fatalf("zeroEmpty=%v round %d: got %+v, %v; want %+v, %v", zeroEmpty, round, s, err, first, firstErr)
			}
			delete(src, "nums.bad")
			var ok S
			if err := d.Decode(&ok, src); err != nil {
				t.Fatalf("zeroEmpty=%v round %d: %v", zeroEmpty, round, err)
			}
			if _, has := ok.Nums["bad"]; has || ok.Nums["ok"] != 5 {
				t.Fatalf("zeroEmpty=%v round %d: Nums = %v", zeroEmpty, round, ok.Nums)
			}
			src["nums.bad"] = []string{"abc"}
		}
	}
}

// Pointers and slices an entry holds are its own. The next entry must not write
// through them.
func TestDecodeMapFieldEntriesAreIndependent(t *testing.T) {
	t.Parallel()

	type S struct {
		Ptrs  map[string]*int     `schema:"ptrs"`
		Lists map[string][]string `schema:"lists"`
	}
	d := NewDecoder()
	for range 100 {
		var s S
		src := map[string][]string{
			"ptrs.a": {"1"}, "ptrs.b": {"2"}, "ptrs.c": {"3"},
			"lists.x": {"p"}, "lists.y": {"q", "r"}, "lists.z": {"s"},
		}
		if err := d.Decode(&s, src); err != nil {
			t.Fatal(err)
		}
		if len(s.Ptrs) != 3 || *s.Ptrs["a"] != 1 || *s.Ptrs["b"] != 2 || *s.Ptrs["c"] != 3 {
			t.Fatalf("Ptrs = %v", s.Ptrs)
		}
		if s.Ptrs["a"] == s.Ptrs["b"] || s.Ptrs["b"] == s.Ptrs["c"] {
			t.Fatal("two entries share one pointer")
		}
		if !reflect.DeepEqual(s.Lists, map[string][]string{"x": {"p"}, "y": {"q", "r"}, "z": {"s"}}) {
			t.Fatalf("Lists = %v", s.Lists)
		}
	}
}

// inlineText keeps a short text in its own array and points into it, as a type
// that saves an allocation per value does.
type inlineText struct {
	inline [16]byte
	text   []byte
}

func (x *inlineText) UnmarshalText(text []byte) error {
	x.text = append(x.inline[:0], text...)
	return nil
}

// UnmarshalText may keep the address of the value it fills. A map value that
// does must not be filled in the pooled value, because its copy in the map
// would read what the pool holds next: zeroes, and then the entries of other
// calls.
func TestDecodeMapFieldValueKeepingItsAddress(t *testing.T) {
	t.Parallel()

	type S struct {
		Labels map[string]inlineText `schema:"labels"`
	}
	texts := func(s S) map[string]string {
		got := map[string]string{}
		for key, label := range s.Labels {
			got[key] = string(label.text)
		}
		return got
	}
	d := NewDecoder()
	var first, second S
	if err := d.Decode(&first, map[string][]string{"labels.a": {"one"}, "labels.b": {"two"}}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a": "one", "b": "two"}
	if got := texts(first); !reflect.DeepEqual(got, want) {
		t.Fatalf("after its own call: Labels = %q, want %q", got, want)
	}
	if err := d.DecodeValues(&second, []string{"labels.c", "labels.d"}, []string{"three", "four"}); err != nil {
		t.Fatal(err)
	}
	if got := texts(first); !reflect.DeepEqual(got, want) {
		t.Fatalf("after another call: Labels = %q, want %q", got, want)
	}
	if got, want := texts(second), (map[string]string{"c": "three", "d": "four"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("Labels = %q, want %q", got, want)
	}
}

func TestDecodeMapFieldNamedTypes(t *testing.T) {
	t.Parallel()

	type Key string
	type Attrs map[Key]mapValueUnmarshaler
	var s struct {
		Attributes Attrs `schema:"attributes"`
	}
	if err := NewDecoder().Decode(&s, map[string][]string{"attributes.a": {"x"}, "attributes.b": {"y"}}); err != nil {
		t.Fatal(err)
	}
	if want := (Attrs{"a": "X", "b": "Y"}); !reflect.DeepEqual(s.Attributes, want) {
		t.Fatalf("Attributes = %v, want %v", s.Attributes, want)
	}
}

// Goroutines decoding map fields through one decoder share its pools. Results
// must not mix.
func TestDecodeMapFieldConcurrent(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]string `schema:"attributes"`
		Counts     map[string]int    `schema:"counts"`
	}
	d := NewDecoder()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for n := range 300 {
				key := strconv.Itoa(g*1000 + n)
				var s S
				err := d.Decode(&s, map[string][]string{"attributes." + key: {key}, "counts." + key: {strconv.Itoa(n)}})
				if err != nil || len(s.Attributes) != 1 || len(s.Counts) != 1 || s.Attributes[key] != key || s.Counts[key] != n {
					t.Errorf("goroutine %d round %d: %+v, %v", g, n, s, err)
					return
				}
			}
		})
	}
	wg.Wait()
}

// A panic in a map entry's decode is recovered like any other and leaves the pool usable.
func TestDecodeMapFieldConverterPanic(t *testing.T) {
	t.Parallel()

	type S struct {
		Attributes map[string]time.Duration `schema:"attributes"`
	}
	d := NewDecoder()
	d.RegisterConverter(time.Duration(0), func(value string) reflect.Value {
		if value == "boom" {
			panic("converter blew up")
		}
		return reflect.ValueOf(time.Second)
	})
	var s S
	if err := d.Decode(&s, map[string][]string{"attributes.a": {"boom"}}); err == nil || !strings.Contains(err.Error(), "converter blew up") {
		t.Fatalf("err = %v, want the panic as an error", err)
	}
	var ok S
	if err := d.Decode(&ok, map[string][]string{"attributes.a": {"1s"}}); err != nil || ok.Attributes["a"] != time.Second {
		t.Fatalf("decode after the panic: %v, %v", ok.Attributes, err)
	}
}

// Elements that unmarshal themselves keep their order. An empty value is
// skipped unless ZeroEmpty is set, and a slice with nothing left is empty and
// not nil.
func TestDecodeUnmarshalerSlice(t *testing.T) {
	t.Parallel()

	type S struct {
		B []rudeBool `schema:"b"`
	}
	for _, tc := range []struct {
		name      string
		zeroEmpty bool
		in        []string
		want      []rudeBool
	}{
		{"values", false, []string{"Yup", "Nope", "yup"}, []rudeBool{true, false, true}},
		{"empty skipped", false, []string{"Yup", "", "Yup"}, []rudeBool{true, true}},
		{"empty zeroed", true, []string{"Yup", "", "Yup"}, []rudeBool{true, false, true}},
		{"leading and trailing empty", true, []string{"", "Yup", ""}, []rudeBool{false, true, false}},
		{"only empty, skipped", false, []string{""}, []rudeBool{}},
		{"only empty, zeroed", true, []string{"", ""}, []rudeBool{false, false}},
		{"no values", false, []string{}, []rudeBool{}},
	} {
		d := NewDecoder()
		d.ZeroEmpty(tc.zeroEmpty)
		var s S
		if err := d.Decode(&s, map[string][]string{"b": tc.in}); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(s.B, tc.want) {
			t.Errorf("%s: B = %#v, want %#v", tc.name, s.B, tc.want)
		}
	}
}

// A value that does not unmarshal fails the field with its index, the slice's type
// and the unmarshaler's error, and leaves the field as it was.
func TestDecodeUnmarshalerSliceError(t *testing.T) {
	t.Parallel()

	type S struct {
		B []rudeBool `schema:"b"`
	}
	s := S{B: []rudeBool{true, true, true}}
	err := NewDecoder().Decode(&s, map[string][]string{"b": {"Yup", "maybe", "Nope"}})
	var me MultiError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want a MultiError", err)
	}
	ce, ok := me["b"].(ConversionError)
	if !ok {
		t.Fatalf("me[b] = %#v, want a ConversionError", me["b"])
	}
	if ce.Key != "b" || ce.Index != 1 || ce.Type != reflect.TypeFor[[]rudeBool]() || ce.Err == nil {
		t.Errorf("ConversionError = %#v", ce)
	}
	if !reflect.DeepEqual(s.B, []rudeBool{true, true, true}) {
		t.Errorf("B = %v after a failed decode, want it untouched", s.B)
	}
}

// The same failure on a slice of pointers, which has a path of its own.
func TestDecodeUnmarshalerSlicePointerElementsError(t *testing.T) {
	t.Parallel()

	type S struct {
		B []*rudeBool `schema:"b"`
	}
	keep := []*rudeBool{new(rudeBool)}
	s := S{B: keep}
	err := NewDecoder().Decode(&s, map[string][]string{"b": {"Yup", "maybe", "Nope"}})
	var me MultiError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want a MultiError", err)
	}
	ce, ok := me["b"].(ConversionError)
	if !ok {
		t.Fatalf("me[b] = %#v, want a ConversionError", me["b"])
	}
	if ce.Key != "b" || ce.Index != 1 || ce.Type != reflect.TypeFor[[]*rudeBool]() || ce.Err == nil {
		t.Errorf("ConversionError = %#v", ce)
	}
	if len(s.B) != 1 || s.B[0] != keep[0] {
		t.Errorf("B = %v after a failed decode, want it untouched", s.B)
	}
}

// Slices of pointers to such elements and of a named slice type keep their results.
func TestDecodeUnmarshalerSliceShapes(t *testing.T) {
	t.Parallel()

	type Flags []rudeBool
	var s struct {
		Ptrs  []*rudeBool `schema:"ptrs"`
		Named Flags       `schema:"named"`
		Whole *[]rudeBool `schema:"whole"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{
		"ptrs": {"Yup", "Nope", "Yup"}, "named": {"Nope", "Yup"}, "whole": {"Yup"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Ptrs) != 3 || *s.Ptrs[0] != true || *s.Ptrs[1] != false || *s.Ptrs[2] != true {
		t.Errorf("Ptrs = %v", s.Ptrs)
	}
	if s.Ptrs[0] == s.Ptrs[2] {
		t.Error("two elements share one pointer")
	}
	if !reflect.DeepEqual(s.Named, Flags{false, true}) {
		t.Errorf("Named = %#v", s.Named)
	}
	if s.Whole == nil || !reflect.DeepEqual(*s.Whole, []rudeBool{true}) {
		t.Errorf("Whole = %v", s.Whole)
	}
}

// Replacing a slice does not write into the old backing array, which a caller may still hold.
func TestDecodeUnmarshalerSliceDoesNotReuseTheOldArray(t *testing.T) {
	t.Parallel()

	type S struct {
		B []rudeBool `schema:"b"`
	}
	old := make([]rudeBool, 2, 8)
	old[0], old[1] = true, true
	s := S{B: old}
	if err := NewDecoder().Decode(&s, map[string][]string{"b": {"Nope"}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.B, []rudeBool{false}) {
		t.Fatalf("B = %v", s.B)
	}
	if !old[0] || !old[1] {
		t.Fatalf("the old backing array was written to: %v", old[:2])
	}
}

// bigUnmarshaler is large enough that sizing a slice of them by the client's
// value count would reserve memory.
type bigUnmarshaler [64 << 10]byte

func (b *bigUnmarshaler) UnmarshalText(text []byte) error {
	if string(text) == "bad" {
		return errors.New("bad")
	}
	b[0] = text[0]
	return nil
}

// A slice of unmarshalers claims memory for the values accepted, whatever was
// sent. The 2048 slots sent here would take 128 MiB. The test reads allocator
// totals, so it does not run in parallel.
func TestDecodeUnmarshalerSliceClaimsWhatItAccepts(t *testing.T) {
	type S struct {
		Big []bigUnmarshaler `schema:"big"`
	}
	const n = 2048
	empty := make([]string, n)
	invalid := make([]string, n)
	for i := range invalid {
		invalid[i] = "bad"
	}
	d := NewDecoder()
	for _, tc := range []struct {
		name    string
		values  []string
		wantErr bool
	}{
		{"empty values", empty, false},
		{"first value fails", invalid, true},
	} {
		src := map[string][]string{"big": tc.values}
		var s S
		var err error
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err = d.Decode(&s, src)
		runtime.ReadMemStats(&after)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s: err = %v, want an error: %v", tc.name, err, tc.wantErr)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > 1<<20 {
			t.Errorf("%s: %d values allocated %d bytes, want well under a megabyte", tc.name, n, got)
		}
		if err == nil && (s.Big == nil || len(s.Big) != 0) {
			t.Errorf("%s: Big = %v, want an empty non-nil slice", tc.name, s.Big)
		}
		if err != nil {
			// The first value's error. Any other means the values never reached
			// the unmarshaler.
			var me MultiError
			if !errors.As(err, &me) {
				t.Fatalf("%s: err = %v, want a MultiError", tc.name, err)
			}
			ce, ok := me["big"].(ConversionError)
			if !ok || ce.Index != 0 || ce.Type != reflect.TypeFor[[]bigUnmarshaler]() || ce.Err == nil {
				t.Errorf("%s: me[big] = %#v, want the first value's ConversionError", tc.name, me["big"])
			}
		}
	}
}

// A slice of unmarshalers counts each growth toward the budget. It therefore
// holds as many of its doublings as the budget has room for, however many
// values are sent. Values that are skipped take nothing.
func TestDecodeCountsUnmarshalerSlices(t *testing.T) {
	t.Parallel()
	type S struct {
		Big []bigUnmarshaler `schema:"big"`
	}
	size := int(reflect.TypeFor[bigUnmarshaler]().Size())
	for _, tc := range []struct {
		name      string
		zeroEmpty bool
		skipped   int    // empty values sent ahead of the accepted ones
		accepted  string // each accepted value
	}{
		{"empty values kept", true, 0, ""},
		{"values", false, 0, "x"},
		{"empty values skipped", false, 1000, "x"},
	} {
		values := func(k int) []string {
			return append(make([]string, tc.skipped), slices.Repeat([]string{tc.accepted}, k)...)
		}
		fit := 0
		for grownBytes(fit+1, tc.skipped+fit+1, size) <= maxAllocBytes {
			fit++
		}
		d := NewDecoder()
		d.ZeroEmpty(tc.zeroEmpty)
		var s S
		if err := d.Decode(&s, map[string][]string{"big": values(fit)}); err != nil {
			t.Fatalf("%s, %d accepted: %v", tc.name, fit, err)
		}
		if len(s.Big) != fit {
			t.Fatalf("%s, %d accepted: decoded %d", tc.name, fit, len(s.Big))
		}
		s = S{Big: make([]bigUnmarshaler, 1)}
		err := d.Decode(&s, map[string][]string{"big": values(fit + 1)})
		if want := (MultiError{"big": errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%s, %d accepted: got %v, want %v", tc.name, fit+1, err, want)
		}
		if len(s.Big) != 1 {
			t.Fatalf("%s, %d accepted: the refused key replaced the field with %d elements", tc.name, fit+1, len(s.Big))
		}
	}
}

// grownBytes is what a slice of size-byte elements that grows as values are
// accepted reserves to hold k elements when it may hold at most limit. The
// first slice is at most sliceBudget, and it is doubled up to limit until it
// holds k.
func grownBytes(k, limit, size int) int {
	total, n := 0, 0
	for n < k {
		if n == 0 {
			n = max(1, sliceBudget/size)
		} else {
			n *= 2
		}
		n = min(n, limit)
		total += n * size
	}
	return total
}

// A slice of boxed elements, pointers or values from a converter, counts each
// growth toward the budget. So does each value a pointer element points to, but
// an empty item kept for ZeroEmpty points to none.
func TestDecodeCountsBoxedSlices(t *testing.T) {
	t.Parallel()
	type S struct {
		Ptrs   []*int              `schema:"ptrs"`
		Chunks []*chunkUnmarshaler `schema:"chunks"`
		Convs  []convECustom       `schema:"convs"`
	}
	ptrSize := int(reflect.TypeFor[*int]().Size())
	intSize := int(reflect.TypeFor[int]().Size())
	chunkSize := int(reflect.TypeFor[chunkUnmarshaler]().Size())
	convSize := int(reflect.TypeFor[convECustom]().Size())
	// list gives k items in one comma-separated value, each k values.
	list := func(item string) func(int) []string {
		return func(k int) []string { return []string{strings.Repeat(item+",", k-1) + item} }
	}
	each := func(item string) func(int) []string {
		return func(k int) []string { return slices.Repeat([]string{item}, k) }
	}
	tests := []struct {
		name, key string
		zeroEmpty bool
		values    func(k int) []string // values that decode to k elements
		counted   func(k int) int      // what decoding them counts
	}{
		{"nil pointers", "ptrs", true, list(""), func(k int) int { return grownBytes(k, k, ptrSize) }},
		{"pointers", "ptrs", false, list("1"), func(k int) int { return grownBytes(k, k, ptrSize) + k*intSize }},
		{"unmarshaled pointers", "chunks", false, each("x"), func(k int) int { return grownBytes(k, k, ptrSize) + k*chunkSize }},
		{"converted items", "convs", false, list("7"), func(k int) int { return grownBytes(k, k, convSize) }},
		// Values that are empty, or that a converter takes whole, take their slots a value at a time.
		{"nil pointers from empty values", "ptrs", true, each(""), func(k int) int { return grownBytes(k, k, ptrSize) }},
		{"converted values", "convs", false, each("7"), func(k int) int { return grownBytes(k, k, convSize) }},
	}
	// field is the slice a key decodes to.
	field := func(s *S, key string) reflect.Value {
		switch key {
		case "ptrs":
			return reflect.ValueOf(&s.Ptrs).Elem()
		case "chunks":
			return reflect.ValueOf(&s.Chunks).Elem()
		}
		return reflect.ValueOf(&s.Convs).Elem()
	}
	for _, tt := range tests {
		fit := 0
		for tt.counted(fit+1) <= maxAllocBytes {
			fit++
		}
		d := NewDecoder()
		d.ZeroEmpty(tt.zeroEmpty)
		d.RegisterConverter(convECustom(0), func(s string) reflect.Value {
			n, err := strconv.Atoi(s)
			if err != nil {
				return reflect.Value{}
			}
			return reflect.ValueOf(convECustom(n))
		})
		var s S
		if err := d.Decode(&s, map[string][]string{tt.key: tt.values(fit)}); err != nil {
			t.Fatalf("%s, %d elements: %v", tt.name, fit, err)
		}
		if got := field(&s, tt.key).Len(); got != fit {
			t.Fatalf("%s, %d elements: decoded %d", tt.name, fit, got)
		}
		// The field starts out set, so the refused key can be seen to leave it be.
		s = S{}
		f := field(&s, tt.key)
		f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		err := d.Decode(&s, map[string][]string{tt.key: tt.values(fit + 1)})
		if want := (MultiError{tt.key: errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%s, %d elements: got %v, want %v", tt.name, fit+1, err, want)
		}
		if got := f.Len(); got != 1 {
			t.Fatalf("%s, %d elements: the refused key replaced the field with %d elements", tt.name, fit+1, got)
		}
	}
}

// A converter may take a value with commas whole, so only the values it refuses
// are split. When it refuses every one, the slice needs room for an element per
// value and per comma.
func TestDecodeBoxedSliceSplitsWhatDoesNotConvert(t *testing.T) {
	t.Parallel()
	type pair string
	type S struct {
		P []pair `schema:"p"`
	}
	d := NewDecoder()
	d.ZeroEmpty(true)
	d.RegisterConverter(pair(""), func(s string) reflect.Value {
		if strings.Count(s, ",") > 1 {
			return reflect.Value{}
		}
		return reflect.ValueOf(pair(s))
	})
	for _, tc := range []struct {
		values []string
		want   []pair
	}{
		{[]string{"a,b", "c,d,e"}, []pair{"a,b", "c", "d", "e"}},
		// Every value splits, the last into three empty items, so the slice is as long as it may be.
		{[]string{"c,d,e", ",,"}, []pair{"c", "d", "e", "", "", ""}},
	} {
		var s S
		if err := d.Decode(&s, map[string][]string{"p": tc.values}); err != nil {
			t.Fatalf("%q: %v", tc.values, err)
		}
		if !reflect.DeepEqual(s.P, tc.want) {
			t.Fatalf("%q: P = %q, want %q", tc.values, s.P, tc.want)
		}
	}
}

// chunkUnmarshaler is 1 KiB, so the first slice holds four and a longer list must grow it.
type chunkUnmarshaler [1 << 10]byte

func (c *chunkUnmarshaler) UnmarshalText(text []byte) error {
	c[0] = text[0]
	return nil
}

// Growing the slice keeps the values already unmarshaled, in order, and ends at the number kept.
func TestDecodeUnmarshalerSliceGrows(t *testing.T) {
	t.Parallel()

	type S struct {
		C []chunkUnmarshaler `schema:"c"`
	}
	for _, tc := range []struct {
		name      string
		zeroEmpty bool
		in        []string
		want      string
	}{
		{"within the first slice", false, []string{"a", "b"}, "ab"},
		{"exactly the first slice", false, []string{"a", "b", "c", "d"}, "abcd"},
		{"past the first slice", false, []string{"a", "b", "c", "d", "e"}, "abcde"},
		{"past two doublings", false, []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}, "abcdefghi"},
		{"empty values skipped", false, []string{"a", "", "b", "", "", "c", "d", "e", "f", "g"}, "abcdefg"},
		{"empty values kept", true, []string{"a", "", "b", "c", "d", "", "e"}, "a\x00bcd\x00e"},
		{"only the empty value", true, []string{""}, "\x00"},
	} {
		d := NewDecoder()
		d.ZeroEmpty(tc.zeroEmpty)
		var s S
		if err := d.Decode(&s, map[string][]string{"c": tc.in}); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := make([]byte, len(s.C))
		for i := range s.C {
			got[i] = s.C[i][0]
		}
		if string(got) != tc.want {
			t.Errorf("%s: first bytes = %q, want %q", tc.name, got, tc.want)
		}
	}
}

type nothing [0]byte

func (*nothing) UnmarshalText([]byte) error { return nil }

func TestDecodeUnmarshalerSliceZeroSizeElements(t *testing.T) {
	t.Parallel()

	var s struct {
		N []nothing `schema:"n"`
	}
	d := NewDecoder()
	if err := d.Decode(&s, map[string][]string{"n": {"x", "", "y", "z"}}); err != nil {
		t.Fatal(err)
	}
	if len(s.N) != 3 {
		t.Errorf("N = %v, want 3 elements", s.N)
	}
}

// Comma separated lists split alike on every path that splits them, empty items and all.
func TestDecodeCommaListsSplitAlike(t *testing.T) {
	t.Parallel()

	type S struct {
		Ints  []int    `schema:"ints"`
		Int32 []int32  `schema:"int32"`
		U16   []uint16 `schema:"u16"`
		Strs  []string `schema:"strs"`
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		var s S
		err := d.Decode(&s, map[string][]string{
			"ints":  {"1,2", ",3,,4,", "5"},
			"int32": {"1,2", ",3,,4,", "5"},
			"u16":   {",", "6"},
			"strs":  {"a,b", ",c"},
		})
		if err != nil {
			t.Fatalf("zeroEmpty=%v: %v", zeroEmpty, err)
		}
		wantInts := []int{1, 2, 3, 4, 5}
		wantInt32 := []int32{1, 2, 3, 4, 5}
		wantU16 := []uint16{6}
		if zeroEmpty {
			wantInts = []int{1, 2, 0, 3, 0, 4, 0, 5}
			wantInt32 = []int32{1, 2, 0, 3, 0, 4, 0, 5}
			wantU16 = []uint16{0, 0, 6}
		}
		if !reflect.DeepEqual(s.Ints, wantInts) || !reflect.DeepEqual(s.Int32, wantInt32) || !reflect.DeepEqual(s.U16, wantU16) {
			t.Errorf("zeroEmpty=%v: Ints=%v Int32=%v U16=%v", zeroEmpty, s.Ints, s.Int32, s.U16)
		}
		if !reflect.DeepEqual(s.Strs, []string{"a,b", ",c"}) {
			t.Errorf("zeroEmpty=%v: Strs = %q", zeroEmpty, s.Strs)
		}
	}
}

// rewrittenItem has a converter that rewrites the source while the decoder reads it.
type rewrittenItem int

// A converter that rewrites a later value of the source while the decoder runs
// makes that value yield more items than its commas allowed for when the decode
// began. The key is reported and its field left unset. Nothing is stored past
// the end of the slice it fills, and the other keys still decode.
func TestDecodeBoxedSliceValuesChangedMidDecode(t *testing.T) {
	t.Parallel()
	type S struct {
		P []*rewrittenItem `schema:"p"`
		N []rewrittenItem  `schema:"n"`
		Q string           `schema:"q"`
	}
	for _, key := range []string{"p", "n"} {
		src := map[string][]string{key: {"1", "2"}, "q": {"kept"}}
		d := NewDecoder()
		d.RegisterConverter(rewrittenItem(0), func(s string) reflect.Value {
			if s == "1" {
				src[key][1] = strings.Repeat("7,", 63) + "7"
			}
			n, err := strconv.Atoi(s)
			if err != nil {
				return reflect.Value{}
			}
			return reflect.ValueOf(rewrittenItem(n))
		})
		var s S
		err := d.Decode(&s, src)
		if want := (MultiError{key: errValuesChanged}); !reflect.DeepEqual(err, want) || s.P != nil || s.N != nil || s.Q != "kept" {
			t.Errorf("%s: err %v, %d and %d elements, Q %q; want only %v, the field unset and q decoded", key, err, len(s.P), len(s.N), s.Q, want)
		}
	}
}

// A converter's value read through an unexported field is refused in a slice
// element as it is in a field. Set refuses it, and the kind setters that stand
// in for Set must not let it through.
func TestDecodeConverterReadOnlyValueRefusedAlike(t *testing.T) {
	t.Parallel()
	type cents int64
	type money struct{ c cents }
	type S struct {
		One  cents    `schema:"one"`
		Many []cents  `schema:"many"`
		Ptrs []*cents `schema:"ptrs"`
	}
	d := NewDecoder()
	d.RegisterConverter(cents(0), func(s string) reflect.Value {
		n, err := strconv.Atoi(s)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(money{c: cents(n)}).Field(0)
	})
	for _, key := range []string{"one", "many", "ptrs"} {
		var s S
		if err := d.Decode(&s, map[string][]string{key: {"7"}}); err == nil || !strings.Contains(err.Error(), "unexported field") {
			t.Errorf("%s: got %v, want Set's refusal of a value read through an unexported field", key, err)
		}
	}
}

// A converter's float32 reaches a slice element bit for bit, as it reaches a
// field. SetFloat would take it through float64 and back, which quiets a
// signaling NaN.
func TestDecodeFloat32SliceKeepsConverterBits(t *testing.T) {
	t.Parallel()
	type f32 float32
	type S struct {
		One  f32    `schema:"one"`
		Many []f32  `schema:"many"`
		Ptrs []*f32 `schema:"ptrs"`
	}
	const signaling = 0x7f800001
	d := NewDecoder()
	d.RegisterConverter(f32(0), func(string) reflect.Value {
		return reflect.ValueOf(f32(math.Float32frombits(signaling)))
	})
	var s S
	if err := d.Decode(&s, map[string][]string{"one": {"x"}, "many": {"x"}, "ptrs": {"x"}}); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]f32{"one": s.One, "many": s.Many[0], "ptrs": *s.Ptrs[0]} {
		if bits := math.Float32bits(float32(got)); bits != signaling {
			t.Errorf("%s: stored %#08x, the converter returned %#08x", name, bits, signaling)
		}
	}
}

// A converter's unsigned integer, float64 and bool reach slice elements through their kinds'
// setters, as its ints and strings do, and as they reach fields.
func TestDecodeConvertedSliceElementsOfEveryKind(t *testing.T) {
	t.Parallel()
	type (
		cUint  uint16
		cFloat float64
		cBool  bool
	)
	type S struct {
		Uints  []cUint  `schema:"uints"`
		Floats []cFloat `schema:"floats"`
		Bools  []cBool  `schema:"bools"`
	}
	d := NewDecoder()
	d.RegisterConverter(cUint(0), func(s string) reflect.Value {
		n, err := strconv.ParseUint(s, 10, 16)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(cUint(n))
	})
	d.RegisterConverter(cFloat(0), func(s string) reflect.Value {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return reflect.Value{}
		}
		return reflect.ValueOf(cFloat(f))
	})
	d.RegisterConverter(cBool(false), func(s string) reflect.Value { return reflect.ValueOf(cBool(s == "yes")) })
	var s S
	if err := d.Decode(&s, map[string][]string{"uints": {"7", "65535"}, "floats": {"1.5", "-2"}, "bools": {"yes", "no"}}); err != nil {
		t.Fatal(err)
	}
	if want := []cUint{7, 65535}; !reflect.DeepEqual(s.Uints, want) {
		t.Errorf("Uints = %v, want %v", s.Uints, want)
	}
	if want := []cFloat{1.5, -2}; !reflect.DeepEqual(s.Floats, want) {
		t.Errorf("Floats = %v, want %v", s.Floats, want)
	}
	if want := []cBool{true, false}; !reflect.DeepEqual(s.Bools, want) {
		t.Errorf("Bools = %v, want %v", s.Bools, want)
	}
}

// A slice whose elements neither convert nor unmarshal themselves is reported
// under its key as having no converter. The elements here are those of a
// [][2]int, which the cache takes for the int its arrays hold.
func TestDecodeSliceOfArraysWithoutConverter(t *testing.T) {
	t.Parallel()
	var s struct {
		Arrs [][2]int `schema:"arrs"`
		Name string   `schema:"name"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{"arrs": {"1"}, "name": {"n"}})
	if me, ok := err.(MultiError); !ok || len(me) != 1 || me["arrs"] == nil ||
		me["arrs"].Error() != "schema: converter not found for [2]int" || s.Name != "n" {
		t.Errorf("got %v and name %q, want no converter for arrs alone", err, s.Name)
	}
}

// textPair is a struct that unmarshals itself from "a:b".
type textPair struct{ A, B string }

func (p *textPair) UnmarshalText(text []byte) error {
	a, b, ok := strings.Cut(string(text), ":")
	if !ok {
		return errors.New("want a:b")
	}
	p.A, p.B = a, b
	return nil
}

// A slice of a type that unmarshals itself needs no converter even if its kind
// has none. That goes for an array type, as a UUID is, and for a struct as a
// map value.
func TestDecodeSliceOfUnmarshalersNeedsNoConverter(t *testing.T) {
	t.Parallel()
	type S struct {
		IDs   []hexID               `schema:"ids"`
		PIDs  []*hexID              `schema:"pids"`
		Pairs map[string][]textPair `schema:"pairs"`
	}
	var s S
	err := NewDecoder().Decode(&s, map[string][]string{
		"ids":     {"01", "0a0b"},
		"pids":    {"01"},
		"pairs.k": {"a:b", "c:d"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []hexID{{0x01}, {0x0a, 0x0b}}; !reflect.DeepEqual(s.IDs, want) {
		t.Errorf("IDs = %x, want %x", s.IDs, want)
	}
	if len(s.PIDs) != 1 || *s.PIDs[0] != (hexID{0x01}) {
		t.Errorf("PIDs = %v, want one ID", s.PIDs)
	}
	if want := []textPair{{"a", "b"}, {"c", "d"}}; !reflect.DeepEqual(s.Pairs["k"], want) {
		t.Errorf("Pairs = %v, want k: %v", s.Pairs, want)
	}
	// A value that does not unmarshal is reported with its index.
	err = NewDecoder().Decode(&s, map[string][]string{"ids": {"01", "zz"}})
	if me, ok := err.(MultiError); !ok || !reflect.DeepEqual(me["ids"], ConversionError{
		Key: "ids", Type: reflect.TypeFor[[]hexID](), Index: 1, Err: hex.InvalidByteError('z'),
	}) {
		t.Errorf("got %#v, want a conversion error at index 1", err)
	}
}

// valuePair unmarshals itself through a value receiver, so it can only check its text.
type valuePair struct{ A string }

func (valuePair) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		return errors.New("empty")
	}
	return nil
}

// A key ending at an index into a slice of arrays of unmarshalers names an
// array, which nothing decodes. It is reported under its own name and does not
// end the whole decode in a panic, whether the element unmarshals through a
// pointer or a value receiver.
func TestDecodeIndexIntoSliceOfUnmarshalerArrays(t *testing.T) {
	t.Parallel()
	type S struct {
		Pairs  [][2]textPair  `schema:"pairs"`
		Values [][2]valuePair `schema:"values"`
		Name   string         `schema:"name"`
	}
	for _, key := range []string{"pairs.0", "values.0"} {
		for _, zero := range []bool{true, false} {
			var s S
			if !zero {
				s.Pairs = [][2]textPair{{{A: "x"}}}
				s.Values = [][2]valuePair{{{A: "x"}}}
			}
			err := NewDecoder().DecodeValues(&s, []string{key, "name"}, []string{"a:b", "n"})
			if me, ok := err.(MultiError); !ok || len(me) != 1 || me[key] == nil {
				t.Errorf("%s, zero %v: got %v (%T), want an error for %s alone", key, zero, err, err, key)
			}
			if s.Name != "n" {
				t.Errorf("%s, zero %v: Name = %q, want the other key decoded", key, zero, s.Name)
			}
		}
	}
}

// ipList is a slice type that unmarshals itself from IP addresses separated by spaces.
type ipList []net.IP

func (l *ipList) UnmarshalText(text []byte) error {
	var ips ipList
	for field := range strings.FieldsSeq(string(text)) {
		var ip net.IP
		if err := ip.UnmarshalText([]byte(field)); err != nil {
			return err
		}
		ips = append(ips, ip)
	}
	*l = ips
	return nil
}

type plainItem struct{ S string }

// plainPair is an array of plain structs that unmarshals itself from "a,b".
type plainPair [2]plainItem

func (p *plainPair) UnmarshalText(text []byte) error {
	a, b, ok := strings.Cut(string(text), ",")
	if !ok {
		return errors.New("want a,b")
	}
	p[0].S, p[1].S = a, b
	return nil
}

// A slice of a type that unmarshals itself is decoded element by element,
// whatever the type's kind. A slice of slices, such as []net.IP, is decoded
// from the field's own key, as a []uuid.UUID is. A slice of arrays of structs
// is decoded from the key naming an index, as a slice of structs that unmarshal
// themselves is. A slice type that unmarshals itself is decoded as a whole, as
// a map type is.
func TestDecodeSlicesOfSelfUnmarshalingTypes(t *testing.T) {
	t.Parallel()
	type S struct {
		IPs    []net.IP               `schema:"ips,required"`
		PIPs   []*net.IP              `schema:"pips"`
		IPP    *[]net.IP              `schema:"ipp"`
		List   ipList                 `schema:"list"`
		Lists  []ipList               `schema:"lists"`
		MIPs   map[string][]net.IP    `schema:"mips"`
		Pairs  []plainPair            `schema:"pairs"`
		PPairs []*plainPair           `schema:"ppairs"`
		MPairs map[string][]plainPair `schema:"mpairs"`
	}
	var s S
	err := NewDecoder().Decode(&s, map[string][]string{
		"ips":      {"10.0.0.1", "::1"},
		"pips":     {"10.0.0.2"},
		"ipp":      {"10.0.0.3"},
		"list":     {"10.0.0.4 10.0.0.5"},
		"lists":    {"10.0.0.6", "10.0.0.7 10.0.0.8"},
		"mips.k":   {"10.0.0.9"},
		"pairs.1":  {"c,d"},
		"ppairs.0": {"e,f"},
		"mpairs.k": {"g,h"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP
	for name, c := range map[string]struct{ got, want any }{
		"IPs":    {s.IPs, []net.IP{ip("10.0.0.1"), ip("::1")}},
		"PIPs":   {len(s.PIPs) == 1 && s.PIPs[0].Equal(ip("10.0.0.2")), true},
		"IPP":    {s.IPP != nil && reflect.DeepEqual(*s.IPP, []net.IP{ip("10.0.0.3")}), true},
		"List":   {s.List, ipList{ip("10.0.0.4"), ip("10.0.0.5")}},
		"Lists":  {s.Lists, []ipList{{ip("10.0.0.6")}, {ip("10.0.0.7"), ip("10.0.0.8")}}},
		"MIPs":   {s.MIPs, map[string][]net.IP{"k": {ip("10.0.0.9")}}},
		"Pairs":  {s.Pairs, []plainPair{{}, {{"c"}, {"d"}}}},
		"PPairs": {len(s.PPairs) == 1 && *s.PPairs[0] == plainPair{{"e"}, {"f"}}, true},
		"MPairs": {s.MPairs, map[string][]plainPair{"k": {{{"g"}, {"h"}}}}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
	// Such a field is checked and reported as any other: a value that does not unmarshal is
	// reported with its index, a required one that is missing as empty.
	err = NewDecoder().Decode(new(S), map[string][]string{"pips": {"10.0.0.2", "bad"}})
	want := MultiError{
		"pips": ConversionError{Key: "pips", Type: reflect.TypeFor[[]*net.IP](), Index: 1, Err: &net.ParseError{Type: "IP address", Text: "bad"}},
		"ips":  EmptyFieldError{Key: "ips"},
	}
	if !reflect.DeepEqual(err, want) {
		t.Errorf("got %#v, want %#v", err, want)
	}
	// An array of structs takes an index, and no key reaches past it.
	for _, key := range []string{"pairs", "pairs.0.s"} {
		err := NewDecoder().Decode(new(S), map[string][]string{key: {"x,y"}, "ips": {"10.0.0.1"}})
		if want := (MultiError{key: UnknownKeyError{Key: key}}); !reflect.DeepEqual(err, want) {
			t.Errorf("%s: got %v, want %v", key, err, want)
		}
	}
}

// A key that ends at a slice element is an error naming the element's type. An
// anonymous struct's name is its whole definition, tags included, so an error
// must not hold a copy of it. A client can raise one per spelling of the key.
//
// Not parallel, as TotalAlloc counts the allocations of every running test.
func TestConverterNotFoundErrorDoesNotCopyTypeText(t *testing.T) {
	elem := reflect.StructOf([]reflect.StructField{{
		Name: "Note",
		Type: reflect.TypeFor[string](),
		Tag:  reflect.StructTag(`schema:"note" validate:"` + strings.Repeat("x", 8000) + `"`),
	}})
	form := reflect.StructOf([]reflect.StructField{{Name: "Lines", Type: reflect.SliceOf(elem), Tag: `schema:"lines"`}})
	const n = 500
	src := make(map[string][]string, n)
	for i := range n {
		src["lines."+strings.Repeat("0", i%20)+strconv.Itoa(i/20+1)] = []string{"x"}
	}
	d := NewDecoder()
	dst := reflect.New(form).Interface()
	_ = d.Decode(dst, src) // the first decode fills the caches

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := d.Decode(dst, src)
	runtime.ReadMemStats(&after)

	var me MultiError
	if !errors.As(err, &me) || len(me) != n {
		t.Fatalf("got %.100v, want %d errors", err, n)
	}
	if got, want := me["lines.1"].Error(), "schema: converter not found for "+elem.String(); got != want {
		t.Fatalf("got %.100q, want %.100q", got, want)
	}
	if got, limit := after.TotalAlloc-before.TotalAlloc, uint64(n*1000); got >= limit {
		t.Fatalf("%d errors naming a type of %d bytes allocated %d bytes, want under %d", n, len(elem.String()), got, limit)
	}
}

// A key fills a required field, or keeps a default away, only through a name
// that reaches the field. The name of an embedded struct does not if a field
// declared before it takes that name, whatever that field does with the key.
// Neither does a tag holding a dot.
func TestRequiredAndDefaultThroughTakenName(t *testing.T) {
	t.Parallel()

	type Auth struct {
		Token string `schema:"token,required"`
		TTL   int    `schema:"ttl,default:60"`
	}
	type Client struct {
		Token string `schema:"token"`
	}
	type scalar struct { // drops auth.token
		Scheme string `schema:"auth"`
		Auth
	}
	type named struct { // decodes auth.token into Client
		Client Client `schema:"auth"`
		Auth
	}
	type mapped struct { // decodes auth.token into an entry of Meta
		Meta map[string]string `schema:"auth"`
		*Auth
	}
	type embeddedFirst struct { // Auth takes the name, so auth.token is its Token
		Auth
		Scheme string `schema:"auth"`
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	for _, tc := range []struct {
		dst   func() any
		taken bool
	}{
		{dst: func() any { return &scalar{} }, taken: true},
		{dst: func() any { return &named{} }, taken: true},
		{dst: func() any { return &mapped{} }, taken: true},
		{dst: func() any { return &embeddedFirst{} }},
	} {
		for _, prefix := range []string{"Auth.", "auth.", "AUTH."} {
			keys, values := []string{prefix + "token", prefix + "ttl"}, []string{"x", "0"}
			m, v := tc.dst(), tc.dst()
			for i, err := range []error{d.Decode(m, pairsMap(keys, values)), d.DecodeValues(v, keys, values)} {
				got := reflect.ValueOf([]any{m, v}[i]).Elem()
				token, ttl := got.FieldByName("Token").String(), got.FieldByName("TTL").Int()
				if !tc.taken {
					if err != nil || token != "x" {
						t.Fatalf("%T, %q: decoded %+v, %v", m, prefix, got, err)
					}
					continue
				}
				requireMissing(t, err, "Auth.token")
				if token != "" || ttl != 60 {
					t.Fatalf("%T, %q: decoded %+v, want no token and the default", m, prefix, got)
				}
			}
		}
		// The promoted names still reach the fields.
		dst := tc.dst()
		if err := d.Decode(dst, map[string][]string{"token": {"x"}, "ttl": {"0"}}); err != nil {
			t.Fatalf("%T: %v", dst, err)
		}
	}
	var n named
	requireMissing(t, d.Decode(&n, map[string][]string{"auth.token": {"x"}}), "Auth.token")
	if n.Client.Token != "x" {
		t.Fatalf("decoded %+v, want the key in Client", n)
	}

	type dotted struct {
		Token string `schema:"auth.token,required"`
		TTL   int    `schema:"auth.ttl,default:60"`
	}
	var s dotted
	requireMissing(t, d.Decode(&s, map[string][]string{"auth.token": {"x"}, "auth.ttl": {"0"}}), "auth.token")
	if s.TTL != 60 {
		t.Fatalf("decoded %+v, want the default", s)
	}
}

type (
	wholeRows  []map[string]string // a slice whose elements nothing decodes
	wholeFlags map[string]bool
	wholePair  [2]complex128 // an array whose elements nothing decodes
	wholeSet   map[string]bool
)

func (s *wholeSet) UnmarshalText(text []byte) error {
	*s = wholeSet{string(text): true}
	return nil
}

// A type with a converter or encoding.TextUnmarshaler is decoded as a whole
// whatever its kind and whatever it holds: as a field, behind a pointer, in a
// slice, and as the value of a map. A slice or array type used to be judged by
// its elements even with a converter of its own. A map of map types used to be
// refused before asking whether they decode themselves, though a map of
// pointers to them was not.
func TestDecodeWholeTypesOfAnyKind(t *testing.T) {
	t.Parallel()

	type S struct {
		Rows      wholeRows            `schema:"rows"`
		RowsPtr   *wholeRows           `schema:"rowsptr"`
		RowsList  []wholeRows          `schema:"rowslist"`
		RowsMap   map[string]wholeRows `schema:"rowsmap"`
		Pair      wholePair            `schema:"pair"`
		PairPtr   *wholePair           `schema:"pairptr"`
		PairList  []wholePair          `schema:"pairlist"`
		PairPtrs  []*wholePair         `schema:"pairptrs"`
		PairMap   map[string]wholePair `schema:"pairmap"`
		Flags     wholeFlags
		FlagsMap  map[string]wholeFlags   `schema:"flagsmap"`
		FlagsPtrs map[string]*wholeFlags  `schema:"flagsptrs"`
		FlagsList map[string][]wholeFlags `schema:"flagslist"`
		SetMap    map[string]wholeSet     `schema:"setmap"`
		Required  map[string]wholeSet     `schema:"required,required"`
	}
	d := NewDecoder()
	d.RegisterConverter(wholeRows{}, func(s string) reflect.Value { return reflect.ValueOf(wholeRows{{"v": s}}) })
	d.RegisterConverter(wholePair{}, func(s string) reflect.Value { return reflect.ValueOf(wholePair{complex(float64(len(s)), 0)}) })
	d.RegisterConverter(wholeFlags{}, func(s string) reflect.Value { return reflect.ValueOf(wholeFlags{s: true}) })

	var s S
	err := d.Decode(&s, map[string][]string{
		"rows": {"a"}, "rowsptr": {"b"}, "rowslist": {"c", "d"}, "rowsmap.k": {"e"},
		"pair": {"1"}, "pairptr": {"22"}, "pairlist": {"333", "1"}, "pairptrs": {"1"}, "pairmap.k": {"22"},
		"flags": {"f"}, "flagsmap.k": {"g"}, "flagsptrs.k": {"h"}, "flagslist.k": {"i", "j"},
		"setmap.k": {"x"}, "setmap.l": {"y"}, "required.k": {"z"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := S{
		Rows: wholeRows{{"v": "a"}}, RowsPtr: &wholeRows{{"v": "b"}}, RowsList: []wholeRows{{{"v": "c"}}, {{"v": "d"}}},
		RowsMap: map[string]wholeRows{"k": {{"v": "e"}}},
		Pair:    wholePair{1}, PairPtr: &wholePair{2}, PairList: []wholePair{{3}, {1}}, PairPtrs: []*wholePair{{1}},
		PairMap: map[string]wholePair{"k": {2}},
		Flags:   wholeFlags{"f": true}, FlagsMap: map[string]wholeFlags{"k": {"g": true}},
		FlagsPtrs: map[string]*wholeFlags{"k": {"h": true}}, FlagsList: map[string][]wholeFlags{"k": {{"i": true}, {"j": true}}},
		SetMap: map[string]wholeSet{"k": {"x": true}, "l": {"y": true}}, Required: map[string]wholeSet{"k": {"z": true}},
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

type mapOfItself map[string]mapOfItself

// A map type that holds itself has no value to decode, and describing one ends.
func TestDecodeMapOfItselfIgnored(t *testing.T) {
	t.Parallel()

	var s struct {
		M mapOfItself `schema:"m"`
	}
	err := NewDecoder().Decode(&s, map[string][]string{"m.a": {"x"}, "m.a.b": {"x"}})
	if errs, ok := err.(MultiError); !ok || len(errs) != 2 || !errors.As(errs["m.a"], new(UnknownKeyError)) || !errors.As(errs["m.a.b"], new(UnknownKeyError)) {
		t.Errorf("got %v, want two unknown keys", err)
	}
}

type EmbeddedSkipped struct {
	Token string `schema:"token"`
}

type EmbeddedCount int

type EmbeddedLabels map[string]string

// Only an embedded pointer whose fields keys can reach is allocated. One that
// the tag "-" skips is never set. One to a type without fields has none to keep
// reachable, and when it was allocated, a count that was not sent could no
// longer be told from one sent as zero.
func TestEmbeddedPointersLeftNil(t *testing.T) {
	t.Parallel()

	type element struct {
		*EmbeddedSkipped `schema:"-"`
		*EmbeddedCount   `schema:"count"`
		Name             string `schema:"name"`
		Size             int    `schema:"size,default:3"`
	}
	type S struct {
		*EmbeddedSkipped `schema:"-"`
		*EmbeddedCount   `schema:"count"`
		*EmbeddedLabels
		Name     string    `schema:"name"`
		Nested   element   `schema:"nested"`
		Elements []element `schema:"elements"`
	}
	for _, src := range []map[string][]string{
		{},
		{"name": {"x"}, "nested.name": {"y"}, "elements.1.name": {"z"}},
	} {
		var s S
		if err := NewDecoder().Decode(&s, src); err != nil {
			t.Fatal(err)
		}
		if s.EmbeddedSkipped != nil || s.EmbeddedCount != nil || s.EmbeddedLabels != nil {
			t.Errorf("%v: got %+v, want its embedded pointers nil", src, s)
		}
		for _, e := range append(s.Elements, s.Nested) {
			if e.EmbeddedSkipped != nil || e.EmbeddedCount != nil {
				t.Errorf("%v: got %+v below, want its embedded pointers nil", src, e)
			}
		}
	}

	var s S
	err := NewDecoder().Decode(&s, map[string][]string{"count": {"0"}, "nested.count": {"2"}, "elements.0.count": {"4"}})
	if err != nil {
		t.Fatal(err)
	}
	if s.EmbeddedCount == nil || *s.EmbeddedCount != 0 || s.Nested.EmbeddedCount == nil || *s.Nested.EmbeddedCount != 2 ||
		len(s.Elements) != 1 || s.Elements[0].EmbeddedCount == nil || *s.Elements[0].EmbeddedCount != 4 {
		t.Errorf("got %+v, want the counts sent", s)
	}

	// Left nil, one with a default takes it.
	var d struct {
		*EmbeddedCount `schema:"count,default:5"`
	}
	if err := NewDecoder().Decode(&d, nil); err != nil || d.EmbeddedCount == nil || *d.EmbeddedCount != 5 {
		t.Errorf("got %v and %+v, want the default 5", err, d)
	}

	// Keys do not reach the fields of a file either, or those of a struct
	// decoded as a whole. A file that was not sent can therefore be told by its
	// nil pointer.
	var w struct {
		*multipart.FileHeader `schema:"file"`
		*time.Time            `schema:"at"`
		Name                  string `schema:"name"`
	}
	if err := NewDecoder().Decode(&w, map[string][]string{"name": {"x"}}); err != nil || w.FileHeader != nil || w.Time != nil {
		t.Errorf("got %v and %+v, want no file and no time", err, w)
	}
	file := &multipart.FileHeader{Filename: "f"}
	err = NewDecoder().Decode(&w, map[string][]string{"at": {"2026-01-02T03:04:05Z"}}, map[string][]*multipart.FileHeader{"file": {file}})
	if err != nil || w.FileHeader != file || w.Time == nil || w.Year() != 2026 {
		t.Errorf("got %v and %+v, want the file and the time sent", err, w)
	}

	// Nothing to allocate or default leaves the walk out.
	type plain struct {
		*EmbeddedSkipped `schema:"-"`
		*EmbeddedCount
		Name string `schema:"name"`
	}
	if NewDecoder().cache.get(reflect.TypeFor[plain]()).needsDefaultsWalk {
		t.Error("embedded pointers that stay nil must not force the defaults walk")
	}
}

type reachDetails struct {
	Number string `schema:"number"`
}

type reachStrict struct {
	Number string `schema:"number,required"`
}

type reachStamp struct{ V string }

// A required embedded struct of an unexported type is provided by a key below
// it wherever the decoder can apply one, which is when it is held by value, or
// behind a pointer the caller set. That it cannot be set itself says nothing
// about its fields. It used to be reported missing even with the value the key
// had set.
func TestRequiredEmbeddedStructReachedThroughItsFields(t *testing.T) {
	t.Parallel()

	type byPointer struct {
		*reachDetails `schema:"details,required"`
	}
	type strict struct {
		*reachStrict `schema:"details,required"`
	}
	type byValue struct {
		reachStrict `schema:"details,required"`
	}
	type form struct {
		Items []byValue  `schema:"items"`
		Ptrs  []*strict  `schema:"ptrs"`
		Named *byPointer `schema:"named"`
	}
	d := NewDecoder()
	src := map[string][]string{"details.number": {"1"}}

	p := byPointer{reachDetails: &reachDetails{}}
	if err := d.Decode(&p, src); err != nil || p.Number != "1" {
		t.Errorf("pointer set by the caller: got %v and %+v", err, p.reachDetails)
	}
	s := strict{reachStrict: &reachStrict{}}
	if err := d.Decode(&s, src); err != nil || s.Number != "1" {
		t.Errorf("with a required field: got %v and %+v", err, s.reachStrict)
	}
	var v byValue
	if err := d.Decode(&v, src); err != nil || v.Number != "1" {
		t.Errorf("by value: got %v and %+v", err, v)
	}
	f := form{Ptrs: []*strict{{reachStrict: &reachStrict{}}}}
	if err := d.Decode(&f, map[string][]string{"items.0.details.number": {"2"}, "ptrs.0.details.number": {"3"}}); err != nil ||
		f.Items[0].Number != "2" || f.Ptrs[0].Number != "3" {
		t.Errorf("in elements: got %v and %+v", err, f)
	}

	// Behind a nil pointer that cannot be set the key is dropped, whether or
	// not a field below is required too.
	requireMissing(t, d.Decode(&byPointer{}, src), "details")
	requireMissing(t, d.Decode(&strict{}, src), "details", "details.number")

	// One decoded as a whole has no key below it, and its own cannot set it.
	type whole struct {
		*reachStamp `schema:"stamp,required"`
	}
	type wholeValue struct {
		reachStamp `schema:"stamp,required"`
	}
	d.RegisterConverter(reachStamp{}, func(s string) reflect.Value { return reflect.ValueOf(reachStamp{V: s}) })
	requireMissing(t, d.Decode(&whole{reachStamp: &reachStamp{}}, map[string][]string{"stamp": {"x"}}), "stamp")
	requireMissing(t, d.Decode(&wholeValue{}, map[string][]string{"stamp": {"x"}}), "stamp")
}

// A field the decoder cannot set is missing whatever its key sends, as the
// value is lost. That is an unexported field, or one of a struct held by an
// unexported field. It used to be so only beside an unexported embedded pointer
// with a required field of its own.
func TestRequiredUnexportedFieldIsMissing(t *testing.T) {
	t.Parallel()

	type inner struct {
		Key string `schema:"key,required"`
	}
	type S struct {
		name  string `schema:"name,required"`
		cfg   inner  `schema:"cfg"`
		Name  string `schema:"public,required"`
		inner `schema:"in"`
	}
	type list struct {
		Items []S `schema:"items"`
	}
	src := map[string][]string{"name": {"x"}, "cfg.key": {"x"}, "public": {"x"}, "in.key": {"x"}}
	keys, values := []string{"name", "cfg.key", "public", "in.key"}, []string{"x", "x", "x", "x"}
	below := map[string][]string{}
	for key, val := range src {
		below["items.0."+key] = val
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		var s S
		requireMissing(t, d.Decode(&s, src), "name", "cfg.key")
		requireMissing(t, d.DecodeValues(&s, keys, values), "name", "cfg.key")
		if s.name != "" || s.cfg.Key != "" || s.Name != "x" || s.Key != "x" {
			t.Errorf("got %+v, want the exported fields alone set", s)
		}
		var l list
		requireMissing(t, d.Decode(&l, below), "items.0.name", "items.0.cfg.key")
	}
}

type TwinPromoted struct {
	ID   string `schema:"ID,required"`
	Note string `schema:"note"`
}

type TwinOther struct {
	Note string `schema:"NOTE"`
}

type TwinUser struct {
	User string `schema:"user"`
	Name string `schema:"name"`
}

// When the names of two fields differ only in case, a key spelled as one of
// them names that one, and a key in any other spelling names the first, as in
// encoding/json. Every spelling used to go to the first, so the second could
// not be decoded (issue #108).
func TestDecodeNamesThatDifferOnlyInCase(t *testing.T) {
	t.Parallel()

	type point struct {
		Low string `schema:"x"`
		Up  string `schema:"X"`
	}
	type S struct {
		Url    string            //nolint:revive // two names that differ in case, as the issue has them
		URL    string            //
		First  string            `schema:"TOKEN"`
		Second string            `schema:"token"`
		In     point             `schema:"in"`
		IN     *point            `schema:"IN"`
		Items  []point           `schema:"items"`
		Meta   map[string]string `schema:"meta"`
		META   map[string]string `schema:"META"`
		TwinPromoted
		Own string `schema:"id"`
		*TwinOther
	}
	for _, tc := range []struct {
		pairs string
		want  S
	}{
		{"Url=a&URL=b", S{Url: "a", URL: "b"}},
		{"url=a", S{Url: "a"}},
		{"uRL=a&URL=b", S{Url: "a", URL: "b"}},
		{"TOKEN=a&token=b", S{First: "a", Second: "b"}},
		{"Token=a", S{First: "a"}},
		{"in.x=a&in.X=b&IN.x=c&IN.X=d", S{In: point{"a", "b"}, IN: &point{"c", "d"}}},
		{"In.X=b", S{In: point{Up: "b"}}},
		{"items.0.x=a&items.0.X=b&ITEMS.1.X=c", S{Items: []point{{"a", "b"}, {Up: "c"}}}},
		{"items.0.x=a&items.0.X=b&items.1.X=c&items.1.x=d&items.2.X=e", S{Items: []point{{"a", "b"}, {"d", "c"}, {Up: "e"}}}},
		{"meta.k=a&META.k=b&Meta.l=c", S{Meta: map[string]string{"k": "a", "l": "c"}, META: map[string]string{"k": "b"}}},
		{"id=a&Id=b", S{Own: "b"}},
		{"ID=a", S{Own: "a"}}, // a field of the struct shadows a promoted one in any case
		{"note=a&NOTE=b", S{TwinPromoted: TwinPromoted{Note: "a"}, TwinOther: &TwinOther{Note: "b"}}},
	} {
		if tc.want.TwinOther == nil {
			tc.want.TwinOther = &TwinOther{} // allocated in every call
		}
		keys, values := splitPairs(tc.pairs)
		d := NewDecoder()
		for range 2 { // the second time from the path cache
			var got S
			err := d.DecodeValues(&got, keys, values)
			requireMissing(t, err, "TwinPromoted.ID")
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s:\ngot  %+v\nwant %+v", tc.pairs, got, tc.want)
			}
		}
	}

	// What the encoder writes under two such names is read back.
	src := point{Low: "1", Up: "2"}
	form := map[string][]string{}
	if err := NewEncoder().Encode(src, form); err != nil {
		t.Fatal(err)
	}
	var back point
	if err := NewDecoder().Decode(&back, form); err != nil || back != src {
		t.Errorf("round trip through %v: got %+v and %v, want %+v", form, back, err, src)
	}
}

// Required, defaults and ZeroEmpty follow the field a key reaches, and not the
// other one whose name differs only in case. That holds below a struct of such
// a name and inside one as well.
func TestRequiredNamesThatDifferOnlyInCase(t *testing.T) {
	t.Parallel()

	type inner struct {
		V string `schema:"v,required"`
	}
	type S struct {
		Low    string `schema:"x,required"`
		Up     string `schema:"X,required"`
		InLow  inner  `schema:"in"`
		InUp   inner  `schema:"In"`
		DefLow int    `schema:"n,default:5"`
		DefUp  int    `schema:"N,default:6"`
	}
	type nested struct {
		S S `schema:"s"`
	}
	type list struct {
		L []S `schema:"l"`
	}
	for _, tc := range []struct {
		pairs   string
		missing []string
		zero    []string // missing with ZeroEmpty
		low, up int
	}{
		{"x=v", []string{"X", "in.v", "In.v"}, nil, 5, 6},
		{"X=v", []string{"x", "in.v", "In.v"}, nil, 5, 6},
		{"x=v&X=v&in.v=a", []string{"In.v"}, nil, 5, 6},
		{"x=v&X=v&In.v=a", []string{"in.v"}, nil, 5, 6},
		{"x=v&X=v&IN.V=a", []string{"In.v"}, nil, 5, 6},
		{"x=v&X=v&in.v=a&In.v=b&n=0", nil, nil, 0, 6},
		{"x=v&X=v&in.V=a&In.V=b&N=0", nil, nil, 5, 0},
		{"x=v&X=v&in.v=a&In.v=b&X=", []string{"X"}, []string{"X"}, 5, 6},
		{"x=v&X=v&in.v=a&In.v=b&IN.V=", nil, []string{"in.v"}, 5, 6},
	} {
		for _, zeroEmpty := range []bool{false, true} {
			d := NewDecoder()
			d.ZeroEmpty(zeroEmpty)
			missing := tc.missing
			if zeroEmpty && tc.zero != nil {
				missing = tc.zero
			}
			for _, prefix := range []string{"", "s.", "S.", "l.0."} {
				keys, values := splitPairs(tc.pairs)
				for i := range keys {
					keys[i] = prefix + keys[i]
				}
				var want []string
				for _, key := range missing {
					want = append(want, strings.ToLower(prefix)+key)
				}
				var dst any
				var s S
				var n nested
				var l list
				var got func() S
				switch prefix {
				case "":
					dst, got = &s, func() S { return s }
				case "l.0.":
					dst, got = &l, func() S { return l.L[0] }
				default:
					dst, got = &n, func() S { return n.S }
				}
				err := d.DecodeValues(dst, keys, values)
				if len(want) == 0 && err != nil {
					t.Errorf("%q: %v", keys, err)
				} else if len(want) > 0 {
					requireMissing(t, err, want...)
				}
				if g := got(); g.DefLow != tc.low || g.DefUp != tc.up {
					t.Errorf("%q: got defaults %d and %d, want %d and %d", keys, g.DefLow, g.DefUp, tc.low, tc.up)
				}
			}
		}
	}
}

// The name of an embedded struct takes keys in any case, even beside a field
// whose name differs from it only in case. Otherwise keys through it that
// decode today would stop decoding.
func TestEmbeddedNameInAnotherCaseThanAField(t *testing.T) {
	t.Parallel()

	var s struct {
		TwinUser `schema:"User"`
	}
	if err := NewDecoder().Decode(&s, map[string][]string{"user.name": {"a"}, "User.user": {"b"}}); err != nil || s.Name != "a" || s.User != "b" {
		t.Errorf("got %v and %+v, want a and b through the embedded struct", err, s)
	}
}

type TwinHolder struct {
	TwinUser `schema:"in"`
}

type TwinIn struct {
	In string `schema:"IN"`
}

// An embedded struct and a field, promoted from the same depth, can have names
// that differ only in case. No spelling then names either of them, and the
// struct's fields are reached as before.
func TestPromotedEmbeddedNameInAnotherCaseThanAField(t *testing.T) {
	t.Parallel()

	type S struct {
		TwinHolder
		TwinIn
	}
	for _, key := range []string{"in", "IN", "In", "in.name", "IN.name"} {
		var got S
		err := NewDecoder().DecodeValues(&got, []string{key}, []string{"v"})
		var errs MultiError
		if !errors.As(err, &errs) || !errors.As(errs[key], new(UnknownKeyError)) || got != (S{}) {
			t.Errorf("%s: got %+v and %v, want an unknown key", key, got, err)
		}
	}
	for _, key := range []string{"name", "TwinHolder.in.name"} {
		var got S
		if err := NewDecoder().DecodeValues(&got, []string{key}, []string{"v"}); err != nil || got.Name != "v" {
			t.Errorf("%s: got %+v and %v, want Name set", key, got, err)
		}
	}
}

// Of two fields with the same tag, a key names the first. That holds as well
// when a third field's tag differs from theirs only in case.
func TestSameTagBesideATwin(t *testing.T) {
	t.Parallel()

	type S struct {
		Low    string `schema:"x"`
		Up     string `schema:"X"`
		Hidden string `schema:"X"`
	}
	keys, values := splitPairs("x=a&X=b")
	want := S{Low: "a", Up: "b"}
	var got S
	if err := NewDecoder().DecodeValues(&got, keys, values); err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
}

type TwinLeft struct {
	Low string `schema:"x,required"`
	Up  string `schema:"X,required"`
}

type TwinRight struct {
	Low string `schema:"x"`
	Up  string `schema:"X"`
}

// Two embedded structs with the same names promote none of them. The names of
// the structs then lead to the fields, behind a pointer as well.
func TestRequiredNamesThatDifferInCaseBehindEmbeddedPointers(t *testing.T) {
	t.Parallel()

	type S struct {
		*TwinLeft
		*TwinRight
	}
	for _, tc := range []struct {
		pairs, missing string
	}{
		{"TwinLeft.x=v", "TwinLeft.X"},
		{"twinleft.x=v", "TwinLeft.X"},
		{"twinleft.X=v", "TwinLeft.x"},
		{"twinleft.x=v&TWINLEFT.X=v", ""},
	} {
		for _, zeroEmpty := range []bool{false, true} {
			d := NewDecoder()
			d.ZeroEmpty(zeroEmpty)
			keys, values := splitPairs(tc.pairs)
			var s S
			err := d.DecodeValues(&s, keys, values)
			if tc.missing != "" {
				requireMissing(t, err, tc.missing)
			} else if err != nil {
				t.Errorf("%s: %v", tc.pairs, err)
			}
		}
	}
}

type TwinDeep struct {
	TwinDeepLow
	TwinDeepUp
}

type TwinDeepLow struct {
	Low string `schema:"ab"`
}

type TwinDeepUp struct {
	Up string `schema:"Ab"`
}

type TwinFlat struct {
	Flat string `schema:"Ab"`
}

type TwinPair struct {
	First  string `schema:"AB"`
	Second string `schema:"Ab"`
}

type TwinCaps struct {
	Caps string `schema:"AB"`
}

type TwinMixed struct {
	TwinDeep
	Low string `schema:"n"`
}

type TwinUpper struct {
	Up string `schema:"N"`
}

// Fields at different embedding depths are not told apart by the case of their
// names. Here the two deeper ones already clash with each other, so the third
// takes every spelling.
func TestShadowedNamesTakeNoSpelling(t *testing.T) {
	t.Parallel()

	type S struct {
		TwinDeep
		TwinFlat
	}
	for _, key := range []string{"Ab", "aB", "ab"} {
		var got S
		want := S{TwinFlat: TwinFlat{"v"}}
		if err := NewDecoder().DecodeValues(&got, []string{key}, []string{"v"}); err != nil || got != want {
			t.Errorf("%s: got %+v and %v, want %+v", key, got, err, want)
		}
	}
}

type TwinHalfDeep struct {
	TwinDeepLow
}

// Where two embedded structs hold such names at different depths, neither field
// is promoted, whichever way the key is spelled. That is so as well when one of
// the structs holds two spellings of the name itself, or when two of three
// structs hold it at one depth.
func TestNamesAtTwoDepthsArePromotedInNoSpelling(t *testing.T) {
	t.Parallel()

	type one struct {
		TwinHalfDeep
		TwinFlat
	}
	type two struct {
		TwinHalfDeep
		TwinPair
	}
	type three struct {
		TwinDeep
		TwinFlat
		TwinCaps
	}
	for _, key := range []string{"ab", "Ab", "aB", "AB"} {
		for _, dst := range []any{&one{}, &two{}, &three{}} {
			err := NewDecoder().DecodeValues(dst, []string{key}, []string{"v"})
			var errs MultiError
			if !errors.As(err, &errs) || !errors.As(errs[key], new(UnknownKeyError)) {
				t.Errorf("%T, %s: got %+v and %v, want an unknown key", dst, key, dst, err)
			}
		}
	}
}

// Two embedded structs hold n and N at one depth, so a key spelled exactly like
// one of them reaches it. That one of the structs has other such names deeper
// down does not matter.
func TestPromotedNamesBesideDeeperTwins(t *testing.T) {
	t.Parallel()

	type S struct {
		TwinMixed
		TwinUpper
	}
	keys, values := splitPairs("n=a&N=b&ab=c&Ab=d")
	want := S{
		TwinMixed: TwinMixed{TwinDeep: TwinDeep{TwinDeepLow{"c"}, TwinDeepUp{"d"}}, Low: "a"},
		TwinUpper: TwinUpper{"b"},
	}
	var got S
	if err := NewDecoder().DecodeValues(&got, keys, values); err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
}

type TwinShadowed struct {
	X string `schema:"name"`
}

type TwinShadowedDeep struct {
	TwinShadowed
}

// A field of a struct shadows the promoted fields whose names differ from its
// own only in case. A key spelled exactly like the promoted one still goes to
// the outer field, and the embedded struct's name leads to the promoted one.
func TestOuterFieldShadowsInAnyCase(t *testing.T) {
	t.Parallel()

	type untagged struct {
		TwinShadowed
		Name string
	}
	type tagged struct {
		TwinShadowed
		Name string `schema:"Name,required"`
	}
	type deep struct {
		TwinShadowedDeep
		Name string `schema:"NAME"`
	}
	type pointer struct {
		*TwinShadowed
		Name string `schema:"naMe,default:d"`
	}
	for _, key := range []string{"name", "Name", "NAME"} {
		var u untagged
		var g tagged
		var p deep
		var r pointer
		for _, tc := range []struct {
			dst  any
			name *string
		}{{&u, &u.Name}, {&g, &g.Name}, {&p, &p.Name}, {&r, &r.Name}} {
			if err := NewDecoder().DecodeValues(tc.dst, []string{key}, []string{"v"}); err != nil || *tc.name != "v" {
				t.Errorf("%T, %s: got %+v and %v, want Name set", tc.dst, key, tc.dst, err)
			}
		}
		if u.X != "" || g.X != "" || p.X != "" || r.X != "" {
			t.Errorf("%s: the shadowed field got %q, %q, %q and %q", key, u.X, g.X, p.X, r.X)
		}

		// ExactNames takes an untagged field's name in any case as well.
		d := NewDecoder()
		d.ExactNames(true)
		var e untagged
		if err := d.DecodeValues(&e, []string{key}, []string{"v"}); err != nil || e.Name != "v" || e.X != "" {
			t.Errorf("ExactNames, %s: got %+v and %v, want Name set", key, e, err)
		}
	}
	var u untagged
	if err := NewDecoder().DecodeValues(&u, []string{"TwinShadowed.name", "name"}, []string{"x", "v"}); err != nil || u.X != "x" || u.Name != "v" {
		t.Errorf("got %+v and %v, want both set", u, err)
	}
}

type stampTime struct{ *time.Time }

type stampOuter struct{ *StampInner }

type StampInner struct{ *time.Time }

// ownText unmarshals itself and embeds a pointer to its own type.
type ownText struct {
	*OwnText
	text *string
}

type OwnText = ownText

func (o ownText) UnmarshalText(text []byte) error {
	if o.text != nil {
		*o.text = string(text)
	}
	return nil
}

// A struct can have its UnmarshalText from a pointer it embeds, which is nil until a key names the struct.
func TestDecodeTextUnmarshalerOfEmbeddedPointer(t *testing.T) {
	const at = "2026-12-22T10:00:00Z"
	want, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	type line struct {
		At    stampTime
		Outer stampOuter
		Name  string
	}
	type form struct {
		Line  line
		Ptr   *stampTime
		Map   map[string]stampTime
		Lines []line
	}
	var f form
	// The second call finds what the first one left.
	for _, src := range []map[string][]string{
		{"line.name": {"a"}, "lines.0.name": {"b"}},
		{
			"line.at": {at}, "line.outer": {at}, "ptr": {at}, "map.x": {at},
			"lines.0.at": {at}, "lines.0.outer": {at}, "lines.1.at": {at},
		},
	} {
		if err := NewDecoder().Decode(&f, src); err != nil {
			t.Fatal(err)
		}
	}
	for name, got := range map[string]*time.Time{
		"line.at": f.Line.At.Time, "line.outer": f.Line.Outer.Time, "ptr": f.Ptr.Time, "map.x": f.Map["x"].Time,
		"lines.0.at": f.Lines[0].At.Time, "lines.0.outer": f.Lines[0].Outer.Time, "lines.1.at": f.Lines[1].At.Time,
	} {
		if got == nil || !got.Equal(want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	if f.Lines[1].Outer.StampInner != nil {
		t.Error("lines.1.outer: allocated without a key")
	}

	var failed form
	if err := NewDecoder().Decode(&failed, map[string][]string{"line.at": {"no time"}}); err == nil || failed.Line.At.Time != nil {
		t.Errorf("a failed call: got %v and error %v, want nil and an error", failed.Line.At.Time, err)
	}
	var own struct{ Own ownText }
	if err := NewDecoder().Decode(&own, map[string][]string{"own": {"x"}}); err != nil {
		t.Error(err)
	}
}

// HugeText is larger than all that one call may allocate.
type HugeText struct{ _ [9 << 20]byte }

func (*HugeText) UnmarshalText([]byte) error { return nil }

type hugeStamp struct{ *HugeText }

type hugeOuter struct{ HugeInner }

type HugeInner struct{ *HugeText }

var errNilText = errors.New("nil receiver")

type nilText struct{}

func (n *nilText) UnmarshalText([]byte) error {
	if n == nil {
		return errNilText
	}
	return nil
}

type hiddenStamp struct{ *nilText }

// An embedded pointer that a struct has its UnmarshalText from stays nil if the
// call may not allocate that much, or if its type is unexported, so that the
// decoder cannot set it.
func TestDecodeTextUnmarshalerOfEmbeddedPointerLeftNil(t *testing.T) {
	t.Parallel()

	var s struct {
		Stamp  hugeStamp
		Outer  hugeOuter
		Hidden hiddenStamp
	}
	for key, want := range map[string]error{"stamp": errAllocLimit, "outer": errAllocLimit, "hidden": errNilText} {
		err := NewDecoder().DecodeValues(&s, []string{key}, []string{"x"})
		var errs MultiError
		if !errors.As(err, &errs) || !errors.Is(errs[key], want) {
			t.Errorf("%s: got %v, want %v", key, err, want)
		}
	}
	if s.Stamp.HugeText != nil || s.Outer.HugeText != nil || s.Hidden.nilText != nil {
		t.Error("an embedded pointer was allocated")
	}
}

type upperTwin struct{ ID string }

type mixedTwin struct{ Id string }

type twinPair struct {
	upperTwin
	mixedTwin
}

type hiddenPart struct{ X string }

// Keys that name no field, in cases another check could let through.
func TestDecodeKeyNamesNoField(t *testing.T) {
	type outer struct{ twinPair }
	type inner struct {
		hiddenPart `schema:"part,required"`
	}
	exact, converts := NewDecoder(), NewDecoder()
	exact.ExactNames(true)
	converts.RegisterConverter(hiddenPart{}, func(s string) reflect.Value { return reflect.ValueOf(hiddenPart{s}) })
	for _, tc := range []struct {
		name string
		d    *Decoder
		dst  any
		src  map[string][]string
	}{
		{"twins promoted two levels up", NewDecoder(), &outer{}, map[string][]string{"id": {"1"}}},
		{"twins under ExactNames", exact, &twinPair{}, map[string][]string{"id": {"1"}}},
		{"below an unexported field", NewDecoder(), &struct{ sec inner }{}, map[string][]string{"sec.part.X": {"1"}}},
		{"an unexported embedded struct decoded as a whole", converts, &struct{ L []inner }{}, map[string][]string{"L.0.part": {"1"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.d.Decode(tc.dst, tc.src); err == nil {
				t.Errorf("no error, got %+v", tc.dst)
			}
		})
	}
}

// readScope only accepts the text "read", in any case.
type readScope string

func (s *readScope) UnmarshalText(text []byte) error {
	if *s = readScope(strings.ToLower(string(text))); *s != "read" {
		return fmt.Errorf("no scope %q", text)
	}
	return nil
}

func TestDecodeMapFieldKeyTypeDecodesTheKey(t *testing.T) {
	t.Parallel()
	type color string
	type scopes struct {
		Flags  map[readScope]bool    `schema:"flags"`
		Names  map[readScope]string  `schema:"names"`
		Lists  map[readScope][]int64 `schema:"lists"`
		Colors map[color]string      `schema:"colors"`
		Plain  map[string]string     `schema:"plain"`
	}
	d := NewDecoder()
	d.RegisterConverter(color(""), func(s string) reflect.Value {
		if s != "red" {
			return reflect.Value{}
		}
		return reflect.ValueOf(color("RED"))
	})
	decoders := map[string]func(dst any, keys, values []string) error{
		"Decode": func(dst any, keys, values []string) error {
			src := map[string][]string{}
			for i, key := range keys {
				src[key] = append(src[key], values[i])
			}
			return d.Decode(dst, src)
		},
		"DecodeValues": func(dst any, keys, values []string) error { return d.DecodeValues(dst, keys, values) },
	}
	for name, decode := range decoders {
		var s scopes
		err := decode(&s,
			[]string{"flags.READ", "names.read", "lists.Read", "lists.Read", "colors.red", "plain.Any"},
			[]string{"true", "n", "1", "2", "c", "p"})
		want := scopes{
			Flags: map[readScope]bool{"read": true}, Names: map[readScope]string{"read": "n"},
			Lists: map[readScope][]int64{"read": {1, 2}}, Colors: map[color]string{"RED": "c"}, Plain: map[string]string{"Any": "p"},
		}
		if err != nil || !reflect.DeepEqual(s, want) {
			t.Errorf("%s: got %+v, %v; want %+v", name, s, err, want)
		}

		// More than manyEntries of one map take a path of their own.
		for _, field := range []string{"flags", "names", "colors"} {
			for _, count := range []int{1, 2, 8} {
				var s scopes
				keys, values := make([]string, count), make([]string, count)
				for i := range keys {
					keys[i], values[i] = field+".admin"+strconv.Itoa(i), "1"
				}
				var multi MultiError
				if err := decode(&s, keys, values); !errors.As(err, &multi) || len(multi) != count {
					t.Errorf("%s: %d keys of %s: err = %v, want one for each", name, count, field, err)
				}
				var conversion ConversionError
				if !errors.As(multi[keys[0]], &conversion) || conversion.Key != keys[0] {
					t.Errorf("%s: %s: err = %#v, want a ConversionError", name, keys[0], multi[keys[0]])
				}
				if len(s.Flags)+len(s.Names)+len(s.Colors) != 0 {
					t.Errorf("%s: %d refused keys of %s set entries: %+v", name, count, field, s)
				}
			}
		}
	}
}
