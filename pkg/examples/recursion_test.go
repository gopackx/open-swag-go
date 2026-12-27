package examples

import (
	"encoding/json"
	"reflect"
	"testing"
)

type node struct {
	Label    string            `json:"label"`
	Next     *node             `json:"next"`
	Children []node            `json:"children"`
	Refs     []*node           `json:"refs"`
	Matrix   [][]node          `json:"matrix"`
	Index    map[string]*node  `json:"index"`
	Groups   map[string][]node `json:"groups"`
}

type left struct {
	Right *right `json:"right"`
}

type right struct {
	Lefts []left `json:"lefts"`
}

type sliceOfSelf []sliceOfSelf

type pointerToSelf *pointerToSelf

type mapOfSelf map[string]mapOfSelf

func TestGeneratorRecursiveTypes(t *testing.T) {
	cases := []struct {
		name  string
		input interface{}
		want  string
	}{
		{"struct", node{}, `{"children":[],"groups":{"key":"value"},"index":{"key":"value"},"label":"string","matrix":[[]],"next":null,"refs":[]}`},
		{"mutual", left{}, `{"right":{"lefts":[]}}`},
		{"slice of recursive", []*right{}, `[{"lefts":[{"right":null}]}]`},
		{"slice type", sliceOfSelf{}, `[]`},
		{"pointer type", pointerToSelf(nil), `null`},
		{"map type", mapOfSelf{}, `{"key":"value"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := json.Marshal(New(Config{}).Generate(c.input))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// Using a type twice side by side is not recursion.
func TestGeneratorRepeatedTypeIsNotRecursion(t *testing.T) {
	type point struct {
		X int `json:"x"`
	}
	type line struct {
		From point  `json:"from"`
		To   *point `json:"to"`
	}
	got := New(Config{}).GenerateJSON(line{})
	want := map[string]interface{}{
		"from": map[string]interface{}{"x": 42},
		"to":   map[string]interface{}{"x": 42},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
