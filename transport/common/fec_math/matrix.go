package fecmath

import "fmt"

// Matrix 表示 GF(2^8) 上的矩阵。
type Matrix struct {
	rows int
	cols int
	data [][]byte
}

// NewMatrix 创建矩阵。
func NewMatrix(rows, cols int) *Matrix {
	m := &Matrix{
		rows: rows,
		cols: cols,
		data: make([][]byte, rows),
	}
	for i := range m.data {
		m.data[i] = make([]byte, cols)
	}
	return m
}

// Rows 返回行数。
func (m *Matrix) Rows() int { return m.rows }

// Cols 返回列数。
func (m *Matrix) Cols() int { return m.cols }

// At 读取元素。
func (m *Matrix) At(r, c int) byte { return m.data[r][c] }

// Set 写入元素。
func (m *Matrix) Set(r, c int, v byte) { m.data[r][c] = v }

// Clone 复制矩阵。
func (m *Matrix) Clone() *Matrix {
	out := NewMatrix(m.rows, m.cols)
	for i := range m.data {
		copy(out.data[i], m.data[i])
	}
	return out
}

// Identity 创建单位矩阵。
func Identity(n int) *Matrix {
	m := NewMatrix(n, n)
	for i := 0; i < n; i++ {
		m.Set(i, i, 1)
	}
	return m
}

// Invert 使用高斯消元法求逆。
// 说明：
// 1. 这里只适用于方阵。
// 2. 若矩阵奇异，则无法求逆。
// 3. 消元过程全部在 GF(2^8) 中进行。
func (m *Matrix) Invert(gf *GF256) (*Matrix, error) {
	if m.rows != m.cols {
		return nil, fmt.Errorf("fecmath: only square matrix can invert")
	}

	n := m.rows
	left := m.Clone()
	right := Identity(n)

	for col := 0; col < n; col++ {
		pivot := col
		for pivot < n && left.At(pivot, col) == 0 {
			pivot++
		}
		if pivot == n {
			return nil, fmt.Errorf("fecmath: singular matrix")
		}
		if pivot != col {
			left.data[pivot], left.data[col] = left.data[col], left.data[pivot]
			right.data[pivot], right.data[col] = right.data[col], right.data[pivot]
		}

		pivotVal := left.At(col, col)
		invPivot := gf.Inv(pivotVal)
		for j := 0; j < n; j++ {
			left.Set(col, j, gf.Mul(left.At(col, j), invPivot))
			right.Set(col, j, gf.Mul(right.At(col, j), invPivot))
		}

		for row := 0; row < n; row++ {
			if row == col {
				continue
			}
			factor := left.At(row, col)
			if factor == 0 {
				continue
			}
			for j := 0; j < n; j++ {
				left.Set(row, j, gf.Sub(left.At(row, j), gf.Mul(factor, left.At(col, j))))
				right.Set(row, j, gf.Sub(right.At(row, j), gf.Mul(factor, right.At(col, j))))
			}
		}
	}
	return right, nil
}

// Multiply 执行矩阵乘法。
func (m *Matrix) Multiply(gf *GF256, other *Matrix) (*Matrix, error) {
	if m.cols != other.rows {
		return nil, fmt.Errorf("fecmath: dimension mismatch")
	}
	out := NewMatrix(m.rows, other.cols)
	for i := 0; i < m.rows; i++ {
		for j := 0; j < other.cols; j++ {
			var v byte
			for k := 0; k < m.cols; k++ {
				v = gf.Add(v, gf.Mul(m.At(i, k), other.At(k, j)))
			}
			out.Set(i, j, v)
		}
	}
	return out, nil
}
