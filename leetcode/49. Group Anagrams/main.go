/*
Given an array of strings strs, group the anagrams together.
You can return the answer in any order.

Example 1:
	Input: strs = ["eat","tea","tan","ate","nat","bat"]
	Output: [["bat"],["nat","tan"],["ate","eat","tea"]]
	Explanation:
		There is no string in strs that can be rearranged to form "bat".
		The strings "nat" and "tan" are anagrams as they can be rearranged to form each other.
		The strings "ate", "eat", and "tea" are anagrams as they can be rearranged to form each other.

Example 2:
	Input: strs = [""]
	Output: [[""]]

Example 3:
	Input: strs = ["a"]
	Output: [["a"]]

Constraints:
	1 <= strs.length <= 104
	0 <= strs[i].length <= 100
	strs[i] consists of lowercase English letters.
*/

package main

func groupAnagrams(strs []string) [][]string {
	mp := make(map[[26]int][]string)

	for _, s := range strs {
		var freq [26]int
		for _, ch := range s {
			freq[ch-'a']++
		}
		mp[freq] = append(mp[freq], s)
	}

	res := make([][]string, 0, len(mp))

	for _, group := range mp {
		res = append(res, group)
	}

	return res
}
