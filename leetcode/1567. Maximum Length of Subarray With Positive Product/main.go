/*
Given an array of integers nums, find the maximum length of a
subarray where the product of all its elements is positive.

A subarray of an array is a consecutive sequence of zero or
more values taken out of that array.

Return the maximum length of a subarray with positive product.

Example 1:
	Input: nums = [1,-2,-3,4]
	Output: 4
	Explanation:
		The array nums already has a positive product of 24.

Example 2:
	Input: nums = [0,1,-2,-3,-4]
	Output: 3
	Explanation:
		The longest subarray with positive product is [1,-2,-3] which has a product of 6.
		Notice that we cannot include 0 in the subarray since that'll make the product 0 which is not positive.

Example 3:
	Input: nums = [-1,-2,-3,0,1]
	Output: 2
	Explanation:
		The longest subarray with positive product is [-1,-2] or [-2,-3].

Constraints:
	1 <= nums.length <= 105
	-109 <= nums[i] <= 109
*/

package main

func getMaxLen(nums []int) int {
	res := 0

	var groups [][]int
	var cur []int

	for _, x := range nums {
		if x == 0 {
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, x)
	}

	if len(cur) > 0 {
		groups = append(groups, cur)
	}

	for _, group := range groups {
		negCount := 0
		firstNeg := -1
		lastNeg := 1

		for i, x := range group {
			if x < 0 {
				negCount += 1

				if firstNeg == -1 {
					firstNeg = i
				}
				lastNeg = i
			}
		}

		if negCount%2 == 0 {
			res = max(res, len(group))
			continue
		}

		left := len(group) - firstNeg - 1
		right := lastNeg

		res = max(res, left, right)
	}

	return res
}
