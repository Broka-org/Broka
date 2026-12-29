package main

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
)

// A tiny causal word model, initialized independently for each participant.
// Each of two previous tokens contributes its own embedding to a tanh hidden layer.
// No downloaded checkpoint, shared vocabulary or remote inference.
const width = 16

type vector [width]float64
type model struct {
	Rhythm                          []int
	Words                           []string
	Left, Right, Output             []vector
	Bias                            []float64
	Count, Lines, Questions, Unique int
	Before, After                   float64
}

var words = regexp.MustCompile(`[\p{L}\x{200c}]{1,35}|[!؟?،,.؛]`)

func tokens(s string) []string { return words.FindAllString(strings.ToLower(s), 4096) }
func (m *model) predict(a, b int, p []float64) vector {
	var h vector
	for j := range h {
		h[j] = math.Tanh(m.Left[a][j] + m.Right[b][j])
	}
	top := math.Inf(-1)
	for i := range p {
		x := m.Bias[i]
		for j, v := range h {
			x += m.Output[i][j] * v
		}
		p[i] = x
		top = math.Max(top, x)
	}
	total := 0.
	for i, v := range p {
		p[i] = math.Exp(v - top)
		total += p[i]
	}
	for i := range p {
		p[i] /= total
	}
	return h
}
func train(ctx context.Context, text string) (model, error) {
	seq := tokens(text)
	counts := map[string]int{}
	for _, w := range seq {
		counts[w]++
	}
	if len(seq) < 80 || len(seq) >= 4096 || len(counts) < 14 {
		return model{}, errors.New("use 80–4095 words and punctuation marks with at least 14 different tokens")
	}
	m := model{Count: len(seq), Lines: 1 + strings.Count(text, "\n"), Questions: counts["?"] + counts["؟"], Unique: len(counts)}
	cut := len(seq) * 9 / 10
	// Vocabulary and fitting use only the first 90%. The tail is for evaluation.
	counts = map[string]int{}
	for _, w := range seq[:cut] {
		counts[w]++
	}
	for w := range counts {
		m.Words = append(m.Words, w)
	}
	sort.Slice(m.Words, func(i, j int) bool {
		a, b := m.Words[i], m.Words[j]
		if counts[a] != counts[b] {
			return counts[a] > counts[b]
		}
		return a < b
	})
	m.Words = append([]string{""}, m.Words[:min(255, len(m.Words))]...)
	n := len(m.Words)
	idx := map[string]int{}
	initWeights := func() []vector {
		v := make([]vector, n)
		for i := range v {
			for j := range v[i] {
				v[i][j] = rand.NormFloat64() * .11
			}
		}
		return v
	}
	m.Left = initWeights()
	m.Right = initWeights()
	m.Output = initWeights()
	m.Bias = make([]float64, n)
	for i, w := range m.Words {
		idx[w] = i
	}
	ids := make([]int, len(seq))
	for i, w := range seq {
		ids[i] = idx[w]
	}
	p := make([]float64, n)
	evaluate := func() float64 {
		sum := 0.
		for i := cut; i < len(ids); i++ {
			m.predict(ids[i-2], ids[i-1], p)
			sum -= math.Log(math.Max(p[ids[i]], 1e-10))
		}
		return sum / float64(len(ids)-cut)
	}
	m.Before = evaluate()
	for epoch := range 12 {
		lr := .09 / (1 + float64(epoch)*.08)
		for _, index := range rand.Perm(cut - 2) {
			if ctx.Err() != nil {
				return model{}, ctx.Err()
			}
			a, b, y := ids[index], ids[index+1], ids[index+2]
			h := m.predict(a, b, p)
			p[y]--
			var grad vector
			for i, delta := range p {
				m.Bias[i] -= lr * delta
				for j, x := range h {
					grad[j] += delta * m.Output[i][j]
					m.Output[i][j] -= lr * delta * x
				}
			}
			for j, x := range h {
				delta := lr * (1 - x*x) * grad[j]
				m.Left[a][j] -= delta
				m.Right[b][j] -= delta
			}
		}
	}
	m.After = evaluate()
	return m, nil
}
func (m *model) reply(prompt string) string {
	idx := map[string]int{}
	for i, w := range m.Words {
		idx[w] = i
	}
	a, b := 0, 0
	for _, w := range tokens(prompt) {
		a, b = b, idx[w]
	}
	p := make([]float64, len(m.Words))
	out := ""
	for j := range 35 {
		m.predict(a, b, p)
		p[0] = 0
		p[b] = 0
		total := 0.
		for i, v := range p {
			p[i] = math.Pow(v, 1.65)
			total += p[i]
		}
		x := rand.Float64() * total
		k := 1
		for ; k < len(p)-1; k++ {
			x -= p[k]
			if x <= 0 {
				break
			}
		}
		w := m.Words[k]
		if !strings.Contains("!؟?،,.؛", w) && out != "" {
			out += " "
		}
		out += w
		if j > 10 && strings.Contains("!؟?.", w) {
			break
		}
		a, b = b, k
	}
	return out
}
