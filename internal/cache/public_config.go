package cache

import (
	"context"
	"fmt"
)

// Keep older contact defaults and retired channels out of cached public responses.
const PublicConfigCachePrefix = "public:config:v2"

func PublicConfigCacheKey(resellerID *uint) string {
	if resellerID == nil {
		return PublicConfigCachePrefix + ":main"
	}
	return fmt.Sprintf("%s:reseller:%d", PublicConfigCachePrefix, *resellerID)
}

func DelAllPublicConfig(ctx context.Context) error {
	if err := Del(ctx, PublicConfigCachePrefix); err != nil {
		return err
	}
	return DelPattern(ctx, PublicConfigCachePrefix+":*")
}
