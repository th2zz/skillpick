package index

import (
	"math"
	"strings"

	"github.com/th2zz/skillpick/internal/skill"
)

// TrigramIndex computes TF-IDF character 3-gram cosine similarity over skill metadata.
type TrigramIndex struct {
	docVecs []map[string]float64
	idf     map[string]float64
}

// NewTrigramIndex builds a normalized character 3-gram index across skills.
func NewTrigramIndex(skills []skill.Skill) *TrigramIndex {
	idx := &TrigramIndex{
		docVecs: make([]map[string]float64, len(skills)),
		idf:     make(map[string]float64),
	}

	df := make(map[string]int)
	rawTF := make([]map[string]int, len(skills))
	for i, sk := range skills {
		text := sk.Name + " " + sk.Name + " " + sk.Description + " " + strings.Join(sk.Keywords, " ") + " " + strings.Join(sk.Headings, " ")
		tf := extractTrigrams(text)
		rawTF[i] = tf
		for gram := range tf {
			df[gram]++
		}
	}

	n := float64(len(skills))
	for gram, count := range df {
		idx.idf[gram] = math.Log(1.0 + (n+1.0)/(float64(count)+1.0))
	}

	for i, tf := range rawTF {
		vec := make(map[string]float64, len(tf))
		var normSq float64
		for gram, cnt := range tf {
			w := (1.0 + math.Log(float64(cnt))) * idx.idf[gram]
			vec[gram] = w
			normSq += w * w
		}
		norm := math.Sqrt(normSq)
		if norm > 0 {
			for gram, w := range vec {
				vec[gram] = w / norm
			}
		}
		idx.docVecs[i] = vec
	}
	return idx
}

// Similarity returns the cosine similarity in [0, 1] between the query and document docIdx.
func (idx *TrigramIndex) Similarity(docIdx int, query string) float64 {
	if docIdx < 0 || docIdx >= len(idx.docVecs) {
		return 0
	}
	qTF := extractTrigrams(query)
	if len(qTF) == 0 {
		return 0
	}

	qVec := make(map[string]float64, len(qTF))
	var normSq float64
	for gram, cnt := range qTF {
		idf, ok := idx.idf[gram]
		if !ok {
			continue
		}
		w := (1.0 + math.Log(float64(cnt))) * idf
		qVec[gram] = w
		normSq += w * w
	}
	norm := math.Sqrt(normSq)
	if norm == 0 {
		return 0
	}

	docVec := idx.docVecs[docIdx]
	var dot float64
	for gram, qw := range qVec {
		if dw, ok := docVec[gram]; ok {
			dot += (qw / norm) * dw
		}
	}
	return dot
}

func extractTrigrams(text string) map[string]int {
	cleaned := strings.ToLower(strings.TrimSpace(text))
	if cleaned == "" {
		return nil
	}
	runes := []rune(" " + cleaned + " ")
	if len(runes) < 3 {
		return nil
	}
	tf := make(map[string]int, len(runes))
	for i := 0; i <= len(runes)-3; i++ {
		g := string(runes[i : i+3])
		if strings.TrimSpace(g) == "" {
			continue
		}
		tf[g]++
	}
	return tf
}
