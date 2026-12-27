package schema

import (
	"reflect"
	"testing"
	"time"
)

type orderInner struct {
	E string `json:"e" validate:"required"`
	D string `json:"d" validate:"required"`
}

type orderBase struct {
	C string `json:"c" validate:"required"`
	orderInner
	B string `json:"b" validate:"required"`
	A string `json:"a" validate:"required"`
}

func TestFromType_EmbeddedRequiredOrderIsStable(t *testing.T) {
	type outer struct {
		orderBase
		Z string `json:"z" validate:"required"`
	}
	want := []string{"z", "c", "b", "a", "e", "d"}
	for i := 0; i < 200; i++ {
		if got := FromType(outer{}).Required; !reflect.DeepEqual(got, want) {
			t.Fatalf("run %d: required = %v, want %v", i, got, want)
		}
	}
}

func TestFromType_DurationIsIntegerNanoseconds(t *testing.T) {
	type T struct {
		TTL  time.Duration  `json:"ttl" example:"90s"`
		Raw  *time.Duration `json:"raw" example:"1000" description:"Raw"`
		Step time.Duration  `json:"step" enum:"1s,1m"`
	}
	p := FromType(T{}).Properties
	for name, s := range p {
		if s.Type != "integer" || s.Format != "int64" {
			t.Errorf("%s = %+v, want integer/int64", name, s)
		}
	}
	if p["ttl"].Example != int64(90*time.Second) || p["ttl"].Description == "" {
		t.Errorf("ttl = %+v", p["ttl"])
	}
	if p["raw"].Example != int64(1000) || p["raw"].Description != "Raw" || !p["raw"].Nullable {
		t.Errorf("raw = %+v", p["raw"])
	}
	assertEnum(t, "step", p["step"].Enum, []interface{}{int64(time.Second), int64(time.Minute)})
}
