package gas

import "errors"

var ErrOutOfGas = errors.New("out of gas")

type Meter struct {
	limit uint64
	used  uint64
}

func NewMeter(limit uint64) *Meter {
	return &Meter{limit: limit}
}
func (m *Meter) Consume(cost uint64) error {
	if cost > m.Remaining() {
		m.used = m.limit
		return ErrOutOfGas
	}
	m.used += cost
	return nil
}
func (m *Meter) Used() uint64 {
	return m.used
}
func (m *Meter) Remaining() uint64 {
	return m.limit - m.used
}

func (m *Meter) Refund(amount uint64) {
	if amount > m.used {
		amount = m.used
	}
	m.used -= amount
}
