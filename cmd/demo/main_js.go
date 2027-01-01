//go:build js

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"syscall/js"
	"time"

	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/pipeline"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
)

// main gives the page one function: backtrack(config, report, bug, ask) returns a promise of a Run as JSON.
// ask(stage, prompt) returns a promise of Claude's JSON answer, as text.
func main() {
	js.Global().Set("backtrack", js.FuncOf(func(_ js.Value, a []js.Value) any {
		cfg, text, bug, ask := a[0].String(), a[1].String(), a[2].String(), asker(a[3])
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, p []js.Value) any {
			go func() {
				out, err := try(cfg, text, bug, ask)
				if err != nil {
					p[1].Invoke(err.Error())
					return
				}
				p[0].Invoke(out)
			}()
			return nil
		}))
	}))
	select {}
}

func try(config, text, bug string, ask func(stage, prompt string) (string, error)) (string, error) {
	var cfg pipeline.Config
	if err := json.Unmarshal([]byte(config), &cfg); err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("the report is empty")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	shop := &fake.Shop{Rand: rand.Float64, Driver: driver(ask)}
	run := play(ctx, cfg, bug, intake.Report{Source: "typed in", Text: intake.Scrub(text)}, shop, investigator{ask})
	b, err := json.Marshal(run)
	return string(b), err
}

func asker(f js.Value) func(stage, prompt string) (string, error) {
	return func(stage, prompt string) (string, error) {
		type answer struct {
			text string
			err  error
		}
		c := make(chan answer, 1)
		ok := js.FuncOf(func(_ js.Value, a []js.Value) any { c <- answer{text: a[0].String()}; return nil })
		bad := js.FuncOf(func(_ js.Value, a []js.Value) any {
			c <- answer{err: fmt.Errorf("Claude: %s", js.Global().Get("String").Invoke(a[0]).String())}
			return nil
		})
		defer ok.Release()
		defer bad.Release()
		f.Invoke(stage, prompt).Call("then", ok, bad)
		r := <-c
		return r.text, r.err
	}
}
