/*
You are given an integer num. You can swap two digits at most once to get the maximum valued number.

Return the maximum valued number you can get.

Example 1:
	Input: num = 2736
	Output: 7236
	Explanation: Swap the number 2 and the number 7.

Example 2:
	Input: num = 9973
	Output: 9973
	Explanation: No swap.

Constraints:
	0 <= num <= 108
*/

package main

func maximumSwap(num int) int {
	mp := make(map[int]int)

	nums := []int{}
	for num > 0 {
		nums = append([]int{num % 10}, nums...)
		num /= 10
	}

	for i, x := range nums {
		mp[x] = i
	}

	for i, x := range nums {
		found := false
		for j := 9; j > x; j-- {
			if ii, ok := mp[j]; ok && i < ii {
				nums[i], nums[mp[j]] = nums[mp[j]], nums[i]
				found = true
				break
			}
		}
		if found {
			break
		}
	}

	res := 0
	for _, x := range nums {
		res = res*10 + x
	}

	return res
}
