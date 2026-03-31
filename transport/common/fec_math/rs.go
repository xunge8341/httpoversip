package fecmath

import "fmt"

// RSCodec 是 Reed-Solomon 编码器。
// 该实现采用“系统码”布局：
// - 前 dataShards 个分片直接保存原始数据
// - 后 parityShards 个分片保存校验数据
type RSCodec struct {
	// gf 是底层有限域运算器。
	gf *GF256

	// dataShards 是数据分片数量。
	dataShards int

	// parityShards 是校验分片数量。
	parityShards int

	// generator 是生成矩阵。
	generator *Matrix
}

// NewRSCodec 创建编码器。
func NewRSCodec(dataShards, parityShards int) (*RSCodec, error) {
	if dataShards <= 0 || parityShards <= 0 {
		return nil, fmt.Errorf("fecmath: invalid shard config")
	}
	gf := NewGF256()

	total := dataShards + parityShards
	vm := NewMatrix(total, dataShards)

	// 构建 Vandermonde 矩阵。
	for r := 0; r < total; r++ {
		base := byte(r + 1)
		for c := 0; c < dataShards; c++ {
			if c == 0 {
				vm.Set(r, c, 1)
				continue
			}
			vm.Set(r, c, gf.Pow(base, c))
		}
	}

	// 取前 dataShards 行求逆，把整个矩阵转换为系统码矩阵。
	top := NewMatrix(dataShards, dataShards)
	for r := 0; r < dataShards; r++ {
		for c := 0; c < dataShards; c++ {
			top.Set(r, c, vm.At(r, c))
		}
	}
	inv, err := top.Invert(gf)
	if err != nil {
		return nil, err
	}
	gen, err := vm.Multiply(gf, inv)
	if err != nil {
		return nil, err
	}

	return &RSCodec{
		gf:           gf,
		dataShards:   dataShards,
		parityShards: parityShards,
		generator:    gen,
	}, nil
}

// Encode 对分片进行编码。
// shards 的长度必须等于 dataShards + parityShards。
// 前 dataShards 项必须为数据；后 parityShards 项由本函数写入。
func (c *RSCodec) Encode(shards [][]byte) error {
	if len(shards) != c.dataShards+c.parityShards {
		return fmt.Errorf("fecmath: shard count mismatch")
	}
	if len(shards[0]) == 0 {
		return fmt.Errorf("fecmath: empty shard")
	}
	size := len(shards[0])
	for i := range shards {
		if len(shards[i]) != size {
			return fmt.Errorf("fecmath: shard size mismatch")
		}
	}
	for parityRow := c.dataShards; parityRow < c.dataShards+c.parityShards; parityRow++ {
		dst := shards[parityRow]
		for i := range dst {
			dst[i] = 0
		}
		for dataIndex := 0; dataIndex < c.dataShards; dataIndex++ {
			coef := c.generator.At(parityRow, dataIndex)
			if coef == 0 {
				continue
			}
			src := shards[dataIndex]
			for i := 0; i < size; i++ {
				dst[i] = c.gf.Add(dst[i], c.gf.Mul(coef, src[i]))
			}
		}
	}
	return nil
}

// Reconstruct 根据可用分片恢复丢失分片。
//
// 参数说明：
// - shards: 分片数组，缺失位置必须预留长度正确的 byte slice
// - present: 对应分片是否存在
//
// 算法步骤：
// 1. 收集可用的 dataShards 个分片
// 2. 用这些分片对应的生成矩阵行构造子矩阵
// 3. 对子矩阵求逆，恢复原始数据分片
// 4. 若需要，再重新编码得到校验分片
func (c *RSCodec) Reconstruct(shards [][]byte, present []bool) error {
	total := c.dataShards + c.parityShards
	if len(shards) != total || len(present) != total {
		return fmt.Errorf("fecmath: invalid reconstruct input")
	}

	size := -1
	for i := range shards {
		if len(shards[i]) > 0 {
			size = len(shards[i])
			break
		}
	}
	if size <= 0 {
		return fmt.Errorf("fecmath: no shard size detected")
	}

	selectedRows := make([]int, 0, c.dataShards)
	for i, ok := range present {
		if ok {
			selectedRows = append(selectedRows, i)
		}
		if len(selectedRows) == c.dataShards {
			break
		}
	}
	if len(selectedRows) < c.dataShards {
		return fmt.Errorf("fecmath: not enough shards to reconstruct")
	}

	sub := NewMatrix(c.dataShards, c.dataShards)
	for r, srcRow := range selectedRows {
		for cidx := 0; cidx < c.dataShards; cidx++ {
			sub.Set(r, cidx, c.generator.At(srcRow, cidx))
		}
	}
	inv, err := sub.Invert(c.gf)
	if err != nil {
		return err
	}

	decoded := make([][]byte, c.dataShards)
	for i := 0; i < c.dataShards; i++ {
		decoded[i] = make([]byte, size)
		for row := 0; row < c.dataShards; row++ {
			coef := inv.At(i, row)
			src := shards[selectedRows[row]]
			for p := 0; p < size; p++ {
				decoded[i][p] = c.gf.Add(decoded[i][p], c.gf.Mul(coef, src[p]))
			}
		}
	}

	for i := 0; i < c.dataShards; i++ {
		copy(shards[i], decoded[i])
		present[i] = true
	}

	for i := c.dataShards; i < total; i++ {
		if len(shards[i]) != size {
			shards[i] = make([]byte, size)
		}
	}
	return c.Encode(shards)
}
