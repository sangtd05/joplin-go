package api

import "crypto/rand"

func cryptoRead(b []byte) {
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
}

func uuidgen() string {
	b := make([]byte, 22)
	cryptoRead(b)
	for i := range b {
		b[i] = errorIDAlphabet[int(b[i])%len(errorIDAlphabet)]
	}
	return string(b)
}
