package model_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/model"
)

func TestParseUserID(t *testing.T) {
	t.Run("accepts a UUID and normalises it to lower case", func(t *testing.T) {
		got, err := model.ParseUserID("  AAAAAAAA-0000-4000-8000-00000000ABCD ")

		require.NoError(t, err)
		assert.Equal(t, model.UserID("aaaaaaaa-0000-4000-8000-00000000abcd"), got)
	})

	invalid := map[string]string{
		"empty":             "",
		"not a uuid":        "user-1",
		"too short":         "00000000-0000-0000-0000-00000000001",
		"too long":          "00000000-0000-0000-0000-0000000000011",
		"misplaced hyphens": "0000000-00000-0000-0000-000000000001",
		"non hex digit":     "0000000g-0000-0000-0000-000000000001",
		"no hyphens":        "000000000000000000000000000000000001",
	}

	for name, raw := range invalid {
		t.Run("rejects "+name, func(t *testing.T) {
			_, err := model.ParseUserID(raw)

			assert.ErrorIs(t, err, model.ErrInvalidUserID)
		})
	}
}
