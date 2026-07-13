/*
Given an integer array nums and an integer k,
return the kth largest element in the array.

Note that it is the kth largest element in the sorted order,
not the kth distinct element.

Can you solve it without sorting?

Example 1:
	Input: nums = [3,2,1,5,6,4], k = 2
	Output: 5

Example 2:
	Input: nums = [3,2,3,1,2,4,5,5,6], k = 4
	Output: 4

Constraints:
	1 <= k <= nums.length <= 105
	-104 <= nums[i] <= 104
*/

package main

// import "container/heap"

func findKthLargest(nums []int, k int) int {
	var part func(lo, hi int) int
	part = func(lo, hi int) int {
		i := lo + 1
		j := hi - 1
		for i <= j {
			if nums[i] < nums[lo] {
				i += 1
			} else if nums[j] > nums[lo] {
				j -= 1
			} else {
				nums[i], nums[j] = nums[j], nums[i]
				i += 1
				j -= 1
			}
		}
		nums[lo], nums[j] = nums[j], nums[lo]
		return j
	}

	lo := 0
	hi := len(nums)
	for {
		mid := part(lo, hi)
		if mid+k == len(nums) {
			return nums[mid]
		}

		if mid+k < len(nums) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
}

type MinQueue []int

func (pq MinQueue) Len() int {
	return len(pq)
}

func (pq MinQueue) Less(i, j int) bool {
	return pq[i] < pq[j]
}

func (pq MinQueue) Swap(i, j int) {
	pq[i], pq[j] = pq[j], pq[i]
}

func (pq *MinQueue) Push(p interface{}) {
	*pq = append(*pq, p.(int))
}

func (pq *MinQueue) Pop() interface{} {
	val := (*pq)[len(*pq)-1]
	*pq = (*pq)[:len(*pq)-1]
	return val
}

func (pq *MinQueue) Front() int {
	val := (*pq)[0]
	return val
}
