package main

import (
	"fmt"
	"log"
)

/*

Билет A:  1  2  3  4  5
Билет B:  1  2  3  4  6
Билет C:  1  2  3  7  8
Билет D:  1  2  9 10 11
Билет E:  1 12 13 14 15
Билет F: 20 21 22 23 24


1 2 3 4 5

2,3,4,5 match
*/

type Ticket struct {
	low  uint64
	high uint64
}

func newTicket(numbers [5]int) (Ticket, error) {
	var ticket Ticket

	for _, num := range numbers {
		idx := num - 1

		word := &ticket.low

		if num >= 64 {
			word = &ticket.high
			idx -= 64
		}

		mask := uint64(1) << idx

		if *word&mask != 0 {
			return Ticket{}, fmt.Errorf("duplicate number")
		}

		*word = *word | mask
	}

	return ticket, nil
}

func count(tickets []Ticket, draw Ticket) [4]uint64 {
	for _, t := range tickets {

	}
}

func main() {
	rawTickets := [][5]int{
		{1, 2, 3, 65, 90},
		{1, 2, 3, 65, 80},
		{1, 2, 3, 70, 80},
		{1, 2, 60, 70, 80},
		{1, 50, 60, 70, 80},
		{10, 20, 30, 40, 50},
		{1, 3, 65, 70, 80},
	}

	winningNumbers := [5]int{1, 2, 3, 65, 90}

	for i, num := range rawTickets {
		ticker, err := newTicket(num)
		if err != nil {
			log.Fatalf("Ticket %d: %v", i+1, err)
		}
	}

}
