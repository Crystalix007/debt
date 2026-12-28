package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"go/scanner"
	"go/token"
	"sort"
	"strconv"
	"strings"
)

const (
	dupWindowTokens = 30
	// Sample every window start so clones are found regardless of the
	// token-offset phase at which their copies begin.
	dupStepTokens   = 1
	maxDupGroups    = 100
	maxFileDupLines = 10
)

type dupFileStat struct {
	tokens   int
	evidence []string
}

type normToken struct {
	text string
	line int
}

type dupLoc struct {
	path  string
	index int
	line  int
}

// analyzeDuplication finds normalized-token window clones across non-test Go
// files. Test files are excluded because table-driven tests legitimately repeat
// structure. Identifiers and literals are normalized to I/L; keywords and
// operators are preserved.
func analyzeDuplication(parsedData map[string][]byte) DuplicationMetrics {
	res := DuplicationMetrics{
		WindowTokens: dupWindowTokens,
		StepTokens:   dupStepTokens,
		fileStats:    make(map[string]dupFileStat),
		fileTokens:   make(map[string]int),
	}
	paths := make([]string, 0, len(parsedData))
	for p := range parsedData {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)

	tokensByPath := make(map[string][]normToken, len(paths))
	for _, p := range paths {
		toks := tokenizeGo(parsedData[p])
		tokensByPath[p] = toks
		res.fileTokens[p] = len(toks)
		res.TotalTokens += len(toks)
	}

	groups := make(map[string][]dupLoc)
	for _, p := range paths {
		toks := tokensByPath[p]
		for start := 0; start+dupWindowTokens <= len(toks); start += dupStepTokens {
			h := hashWindow(toks[start : start+dupWindowTokens])
			groups[h] = append(groups[h], dupLoc{path: p, index: start, line: toks[start].line})
		}
	}

	hashes := make([]string, 0, len(groups))
	for h := range groups {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)

	marks := make(map[string][]bool, len(paths))
	for _, p := range paths {
		marks[p] = make([]bool, len(tokensByPath[p]))
	}
	evidenceByPath := make(map[string]map[int]bool, len(paths))
	var dupGroups []DuplicateGroup

	for _, h := range hashes {
		locs := groups[h]
		if len(locs) < 2 {
			continue
		}
		sort.Slice(locs, func(i, j int) bool {
			if locs[i].path != locs[j].path {
				return locs[i].path < locs[j].path
			}
			return locs[i].index < locs[j].index
		})
		if !isDuplicatedLocations(locs, dupWindowTokens) {
			continue
		}
		for _, loc := range locs {
			m := marks[loc.path]
			for j := loc.index; j < loc.index+dupWindowTokens && j < len(m); j++ {
				m[j] = true
			}
			if evidenceByPath[loc.path] == nil {
				evidenceByPath[loc.path] = make(map[int]bool)
			}
			evidenceByPath[loc.path][loc.line] = true
		}
		if len(dupGroups) < maxDupGroups {
			dg := DuplicateGroup{Hash: h, Tokens: dupWindowTokens, Locations: make([]DuplicateLocation, 0, len(locs))}
			for _, loc := range locs {
				dg.Locations = append(dg.Locations, DuplicateLocation{Path: loc.path, Line: loc.line, TokenIndex: loc.index})
			}
			dupGroups = append(dupGroups, dg)
		}
	}

	for _, p := range paths {
		m := marks[p]
		count := 0
		for _, v := range m {
			if v {
				count++
			}
		}
		lines := make([]int, 0, len(evidenceByPath[p]))
		for ln := range evidenceByPath[p] {
			lines = append(lines, ln)
		}
		sort.Ints(lines)
		if len(lines) > maxFileDupLines {
			lines = lines[:maxFileDupLines]
		}
		ev := make([]string, 0, len(lines))
		for _, ln := range lines {
			ev = append(ev, p+":"+strconv.Itoa(ln)+" duplicated token window ("+strconv.Itoa(dupWindowTokens)+" tokens)")
		}
		res.fileStats[p] = dupFileStat{tokens: count, evidence: ev}
		res.DuplicatedTokens += count
	}
	if res.TotalTokens > 0 {
		res.Ratio = float64(res.DuplicatedTokens) / float64(res.TotalTokens)
	}
	res.Groups = dupGroups
	return res
}

func isDuplicatedLocations(locs []dupLoc, window int) bool {
	// Locations are sorted by path then index.
	if locs[0].path != locs[len(locs)-1].path {
		return true
	}
	return locs[len(locs)-1].index-locs[0].index >= window
}

func hashWindow(toks []normToken) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 {
			b.WriteByte('\x1f')
		}
		b.WriteString(t.text)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func tokenizeGo(src []byte) []normToken {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)
	var out []normToken
	for {
		pos, tok, _ := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON || tok == token.ILLEGAL {
			continue
		}
		text := tok.String()
		switch tok {
		case token.IDENT:
			text = "I"
		case token.INT, token.FLOAT, token.IMAG, token.CHAR, token.STRING:
			text = "L"
		}
		out = append(out, normToken{text: text, line: file.Position(pos).Line})
	}
	return out
}
