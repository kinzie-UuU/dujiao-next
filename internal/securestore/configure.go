package securestore

import securestoreserializer "uuuaigc.com/api/internal/securestore/serializer"

func Configure(secret string) error {
	return securestoreserializer.Configure(secret)
}
