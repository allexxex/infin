package main

func protectRules(_ string, data []byte, protect bool) ([]byte, error) {
	return cryptUserData(data, protect, ruleLimit+2*ruleHeader)
}
