package repository

import (
	"context"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	sqlmock "github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAliyunAccountFilterMatchesCompatibleHosts(t *testing.T) {
	re := regexp.MustCompile("(?i)" + aliyunOpenAIBaseURLPattern)
	for _, endpoint := range []string{
		"https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1", "https://maas.qianwenaiapi.com",
		"https://AP-SOUTHEAST-1.maas.qianwenaiapi.com:443", "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1",
		"https://cn-beijing.maas.qianwenaiapi.com.invalid", "https://user@cn-beijing.maas.qianwenaiapi.com",
		"https://unlisted.maas.qianwenaiapi.com", "https://other.example/cn-beijing.maas.qianwenaiapi.com",
		"https://dashscope.aliyuncs.com/compatible-mode/v1", "https://DASHSCOPE.ALIYUNCS.CN",
		"https://coding.dashscope.aliyuncs.com/v1", "https://coding-intl.dashscope.aliyuncs.com/v1",
		"http://dashscope-us.aliyuncs.com:8080/compatible-mode/v1", "https://dashscope-intl.aliyuncs.com",
		"  https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1  ", "https://token-plan.cn-beijing.maas.aliyuncs.cn/v1",
		"", "https://api.openai.com/v1", "https://notdashscope.aliyuncs.com/v1",
		"https://dashscope.aliyuncs.com@other.example/v1", "https://other.example/dashscope.aliyuncs.com",
		"https://ws.cn-beijing.maas.aliyuncs.com.other.example/v1", "https://dashscope.aliyuncs.com:443.other.example",
		"dashscope.aliyuncs.com/v1", "ftp://dashscope.aliyuncs.com/v1",
	} {
		require.Equal(t, aliyun.IsCompatibleBaseURL(endpoint), re.MatchString(endpoint), endpoint)
	}
}

func TestAccountListAliyunFilterAppliedBeforeCountAndPagination(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	client := dbent.NewClient(dbent.Driver(sql.OpenDB(dialect.Postgres, db)))
	repo := NewAccountRepository(client, db, nil)
	filter := `"platform" = \$1.*"type" = \$2.*"credentials"->>'base_url' ~\* \$3`
	mock.ExpectQuery(`SELECT COUNT.* FROM "accounts" WHERE .*`+filter).
		WithArgs(service.PlatformOpenAI, service.AccountTypeAPIKey, aliyunOpenAIBaseURLPattern).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(`SELECT .* FROM "accounts" WHERE .*`+filter+`.*LIMIT 2 OFFSET 2`).
		WithArgs(service.PlatformOpenAI, service.AccountTypeAPIKey, aliyunOpenAIBaseURLPattern).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	items, result, err := repo.ListWithFilters(context.Background(), pagination.PaginationParams{Page: 2, PageSize: 2}, "aliyun_openai", "", "", "", 0, "")
	require.NoError(t, err)
	require.Empty(t, items)
	require.EqualValues(t, 2, result.Total)
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformDashScope} {
		mock.ExpectQuery(`SELECT COUNT.* FROM "accounts" WHERE .*"platform" = \$1`).
			WithArgs(platform).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery(`SELECT .* FROM "accounts" WHERE .*"platform" = \$1`).
			WithArgs(platform).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		_, _, err := repo.ListWithFilters(context.Background(), pagination.DefaultPagination(), platform, "", "", "", 0, "")
		require.NoError(t, err)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
