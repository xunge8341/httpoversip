package fecmath

import "fmt"

func SolveGF2(matrix [][]bool, rhs []bool) ([]bool, error) {
	if len(matrix) == 0 || len(matrix) != len(rhs) {
		return nil, fmt.Errorf("invalid augmented system")
	}
	rows := len(matrix)
	cols := len(matrix[0])
	aug := make([][]bool, rows)
	for i := 0; i < rows; i++ {
		if len(matrix[i]) != cols {
			return nil, fmt.Errorf("ragged matrix")
		}
		aug[i] = append(append([]bool{}, matrix[i]...), rhs[i])
	}
	pivotRow := 0
	pivots := make([]int, 0, cols)
	for col := 0; col < cols && pivotRow < rows; col++ {
		pivot := -1
		for r := pivotRow; r < rows; r++ {
			if aug[r][col] {
				pivot = r
				break
			}
		}
		if pivot == -1 {
			continue
		}
		aug[pivotRow], aug[pivot] = aug[pivot], aug[pivotRow]
		for r := 0; r < rows; r++ {
			if r != pivotRow && aug[r][col] {
				for c := col; c <= cols; c++ {
					aug[r][c] = aug[r][c] != aug[pivotRow][c]
				}
			}
		}
		pivots = append(pivots, col)
		pivotRow++
	}
	for r := pivotRow; r < rows; r++ {
		allZero := true
		for c := 0; c < cols; c++ {
			if aug[r][c] {
				allZero = false
				break
			}
		}
		if allZero && aug[r][cols] {
			return nil, fmt.Errorf("no solution")
		}
	}
	out := make([]bool, cols)
	for r, c := range pivots {
		out[c] = aug[r][cols]
	}
	return out, nil
}

func XOR(parts ...[]byte) []byte {
	maxLen := 0
	for _, p := range parts {
		if len(p) > maxLen {
			maxLen = len(p)
		}
	}
	out := make([]byte, maxLen)
	for _, p := range parts {
		for i := range p {
			out[i] ^= p[i]
		}
	}
	return out
}
