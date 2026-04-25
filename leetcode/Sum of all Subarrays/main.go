/*
Given an integer array ‘arr[]’ of size n,
find sum of all sub-arrays of given array.

Input   : arr[] = {1, 2, 3}
Output  : 20
Explanation : {1} + {2} + {3} + {2 + 3} +
              {1 + 2} + {1 + 2 + 3} = 20

Input  : arr[] = {1, 2, 3, 4}
Output : 50
*/

package main

func sumOfAllSubarrays(nums []int) int {
	res := 0
	n := len(nums)
	//                 L         R
	//     There are (i + 1) * (n - i) substrings containing A[i] element
	for i, v := range nums {
		cntSubs := (i + 1) * (n - i)
		res += cntSubs * v
	}
	return res
}
