package shop

import (
	"fmt"
	str "strings"
)

// Order is mentioned here, and price too.
type Order struct {
	Price, Count int
	Customer
	*fmt.Stringer
}

type ID = int64

type Store[T any] interface {
	Find(id ID) (*T, error)
}

const limit, floor = 10, 1

var ErrEmpty = fmt.Errorf("empty Order")

func (o *Order) Total(rate int) (sum int) {
	local := o.Price * rate
	for i, v := range []int{1} {
		local += i + v
	}
	func(inner int) { _ = inner + local }(1)
	if n, err := fmt.Println(); err != nil {
		_ = n
	}
	const step = 2
	var other int = step
	type pair struct{ left int }
	_ = pair{left: other}
	switch t := any(o).(type) {
	case *Order:
		_ = t
	}
	return local
}

func New(price int) *Order {
	o := &Order{Price: price, Count: limit}
	o.Total(1)
	str.ToUpper("New")
	return o
}
