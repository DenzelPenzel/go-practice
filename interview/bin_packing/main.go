package main

import (
	"math"
	"sort"
)

// Solve bin packing:
//
// - Server allocation: You have N tasks with memory requirements
// and servers with fixed RAM. Minimize the number of servers.
//
// - Container packing: Ship items in boxes of fixed volume. Minimize boxes used.
//
// - Job scheduling with deadlines: Assign jobs to machines
// where each machine has a capacity per time window.
//
// - Disk partition management: Files of various sizes
// need to go onto fixed-size partitions.

type Item2D struct {
	CPU, Mem int
}

func FirstFitDecreasing2D(items []Item2D, cpuCap, memCap int) int {
	sorted := make([]Item2D, len(items))
	copy(sorted, items)

	sort.Slice(sorted, func(i, j int) bool {
		aMax := math.Max(float64(sorted[i].CPU)/float64())
	})

}

func FirstFitDecreasing(items []int, capacity int) (int, []int) {
	sorted := make([]int, capacity)
	copy(sorted, items)
	sort.Sort(sort.Reverse(sort.IntSlice(sorted)))

	var bins []int

	for _, x := range sorted {
		placed := false
		for i := range bins {
			if bins[i]+x <= capacity {
				placed = true
				bins[i] += x
				break
			}
		}
		if !placed {
			bins = append(bins, x)
		}
	}

	return len(bins), bins
}
