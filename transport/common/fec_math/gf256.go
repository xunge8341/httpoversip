package fecmath

// GF256 表示 GF(2^8) 上的有限域运算器。
type GF256 struct {
	exp [512]byte
	log [256]byte
}

// NewGF256 创建一个 GF(2^8) 运算器。
func NewGF256() *GF256 {
	g := &GF256{}
	const primitive = 0x11d

	x := 1
	for i := 0; i < 255; i++ {
		g.exp[i] = byte(x)
		g.log[byte(x)] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= primitive
		}
	}
	for i := 255; i < 512; i++ {
		g.exp[i] = g.exp[i-255]
	}
	return g
}

// Add 执行有限域加法。
// 在 GF(2^8) 中，加法与减法等价，均为 XOR。
func (g *GF256) Add(a, b byte) byte { return a ^ b }

// Sub 执行有限域减法。
// 在 GF(2^8) 中，减法与加法完全相同。
func (g *GF256) Sub(a, b byte) byte { return a ^ b }

// Mul 执行有限域乘法。
func (g *GF256) Mul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return g.exp[int(g.log[a])+int(g.log[b])]
}

// Div 执行有限域除法。
func (g *GF256) Div(a, b byte) byte {
	if a == 0 {
		return 0
	}
	if b == 0 {
		panic("fecmath: divide by zero")
	}
	return g.exp[int(g.log[a])+255-int(g.log[b])]
}

// Pow 计算 a 的 n 次方。
func (g *GF256) Pow(a byte, n int) byte {
	if n == 0 {
		return 1
	}
	if a == 0 {
		return 0
	}
	logA := int(g.log[a])
	return g.exp[(logA*n)%255]
}

// Inv 求乘法逆元。
func (g *GF256) Inv(a byte) byte {
	if a == 0 {
		panic("fecmath: inverse of zero")
	}
	return g.exp[255-int(g.log[a])]
}
