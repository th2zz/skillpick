package index

import (
	"math"
	"strings"

	"github.com/th2zz/skillpick/internal/skill"
)

const (
	fieldName = iota
	fieldKeywords
	fieldDescription
	fieldHeadings
	fieldBody
	numFields
)

var defaultFieldWeights = [numFields]float64{3.5, 2.5, 2.2, 1.3, 0.5}

type bm25Doc struct {
	skillIdx    int
	fieldTF     [numFields]map[string]int
	fieldLen    [numFields]int
	allTerms    map[string]struct{}
	exactIdents map[string]struct{}
}

// BM25FIndex ranks skills using multi-field Okapi BM25F.
type BM25FIndex struct {
	docs        []bm25Doc
	df          map[string]int
	avgFieldLen [numFields]float64
	k1          float64
	b           float64
}

// NewBM25FIndex builds a multi-field BM25F index across skills.
func NewBM25FIndex(skills []skill.Skill) *BM25FIndex {
	idx := &BM25FIndex{
		docs: make([]bm25Doc, len(skills)),
		df:   make(map[string]int),
		k1:   1.2,
		b:    0.75,
	}

	var totalLen [numFields]int
	for i, sk := range skills {
		d := bm25Doc{
			skillIdx:    i,
			allTerms:    make(map[string]struct{}),
			exactIdents: make(map[string]struct{}),
		}
		fieldTexts := [numFields]string{
			sk.Name,
			strings.Join(sk.Keywords, " "),
			sk.Description,
			strings.Join(sk.Headings, " "),
			sk.Body,
		}
		for f := 0; f < numFields; f++ {
			toks := Tokenize(fieldTexts[f])
			tf := make(map[string]int, len(toks))
			for _, t := range toks {
				tf[t]++
				d.allTerms[t] = struct{}{}
			}
			d.fieldTF[f] = tf
			d.fieldLen[f] = len(toks)
			totalLen[f] += len(toks)
		}
		for _, id := range ExtractIdentifiers(sk.Name + " " + sk.Description + " " + strings.Join(sk.Keywords, " ")) {
			d.exactIdents[id] = struct{}{}
		}
		for t := range d.allTerms {
			idx.df[t]++
		}
		idx.docs[i] = d
	}

	n := float64(len(skills))
	if n > 0 {
		for f := 0; f < numFields; f++ {
			idx.avgFieldLen[f] = float64(totalLen[f]) / n
			if idx.avgFieldLen[f] < 1 {
				idx.avgFieldLen[f] = 1
			}
		}
	}
	return idx
}

func (idx *BM25FIndex) idf(term string) float64 {
	n := float64(len(idx.docs))
	df := float64(idx.df[term])
	return math.Log(1.0 + (n-df+0.5)/(df+0.5))
}

// ScoreDescriptionOnly computes Okapi BM25 over skill name + description only (baseline ablation).
func (idx *BM25FIndex) ScoreDescriptionOnly(docIdx int, qTerms []string) (float64, []string, int) {
	return idx.scoreFields(docIdx, qTerms, []int{fieldName, fieldDescription}, [numFields]float64{2.0, 2.2, 0, 0, 0})
}

// ScoreAllFields computes multi-field BM25F across all five skill fields and counts metadata/heading hits.
func (idx *BM25FIndex) ScoreAllFields(docIdx int, qTerms []string) (float64, []string, int) {
	return idx.scoreFields(docIdx, qTerms, []int{fieldName, fieldKeywords, fieldDescription, fieldHeadings, fieldBody}, defaultFieldWeights)
}

func (idx *BM25FIndex) scoreFields(docIdx int, qTerms []string, fields []int, weights [numFields]float64) (float64, []string, int) {
	if docIdx < 0 || docIdx >= len(idx.docs) || len(qTerms) == 0 {
		return 0, nil, 0
	}
	d := idx.docs[docIdx]
	var score float64
	var matched []string
	var metaHits int
	seen := make(map[string]struct{}, len(qTerms))

	for _, t := range qTerms {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}

		var pseudoTF float64
		hitMeta := false
		for _, f := range fields {
			cnt := d.fieldTF[f][t]
			if cnt == 0 {
				continue
			}
			if f != fieldBody {
				hitMeta = true
			}
			norm := 1.0 - idx.b + idx.b*(float64(d.fieldLen[f])/idx.avgFieldLen[f])
			if norm < 0.25 {
				norm = 0.25
			}
			pseudoTF += weights[f] * (float64(cnt) / norm)
		}
		if pseudoTF == 0 {
			continue
		}
		matched = append(matched, t)
		if hitMeta {
			metaHits++
		}
		idf := idx.idf(t)
		score += idf * (pseudoTF * (idx.k1 + 1.0)) / (pseudoTF + idx.k1)
	}
	return score, matched, metaHits
}

// NormalizeScore maps a raw BM25F score onto [0, 1) using query-IDF saturation.
func (idx *BM25FIndex) NormalizeScore(raw float64, qTerms []string, scale float64) float64 {
	if raw <= 0 || len(qTerms) == 0 {
		return 0
	}
	var qIDF float64
	seen := make(map[string]struct{}, len(qTerms))
	for _, t := range qTerms {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		v := idx.idf(t)
		if v < 0.25 {
			v = 0.25
		}
		qIDF += v
	}
	denom := qIDF*scale + 0.5
	return 1.0 - math.Exp(-raw/denom)
}

// ExactMatchBonus returns a bounded bonus when query identifiers match the skill name or distinctive metadata identifiers.
func (idx *BM25FIndex) ExactMatchBonus(docIdx int, skillName string, queryIdents []string) float64 {
	if docIdx < 0 || docIdx >= len(idx.docs) || len(queryIdents) == 0 {
		return 0
	}
	lowerName := strings.ToLower(skillName)
	d := idx.docs[docIdx]
	var bonus float64
	for _, qid := range queryIdents {
		if qid == lowerName {
			bonus += 0.35
			continue
		}
		if _, ok := d.exactIdents[qid]; ok {
			isCompound := strings.ContainsAny(qid, "-_.")
			if isCompound || idx.idf(qid) >= 1.5 {
				bonus += 0.10
			}
		}
	}
	if bonus > 0.38 {
		bonus = 0.38
	}
	return bonus
}

// MaxTermIDF returns the highest IDF among the given terms.
func (idx *BM25FIndex) MaxTermIDF(terms []string) float64 {
	var best float64
	for _, t := range terms {
		if v := idx.idf(t); v > best {
			best = v
		}
	}
	return best
}
