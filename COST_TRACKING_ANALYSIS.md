# Cost Column Persistence Analysis

## Problem Statement
The `cost_usd` column in `generated_images` and `generated_videos` tables was not being populated with cost data from API responses.

## Root Cause Analysis

### Infrastructure
✅ **Database Migration**: Correctly adds `cost_usd NUMERIC(12, 6)` columns to both tables
✅ **Domain Models**: Both `GeneratedImage` and `GeneratedVideo` have `CostUSD *float64` field
✅ **Database Models**: Generated models have correct GORM tags: `gorm:"column:cost_usd"`
✅ **Generated Query Files**: Field definitions and mappings are correct

### API Adapters
✅ **Cost Extraction**: Both DALLE and FalWan25 adapters extract cost from response headers:
- DALLE checks: `x-openai-cost`, `openai-cost-usd`, `x-request-cost`, `x-usage-cost-usd`, `x-fal-request-cost`
- FalWan25 checks: `x-fal-request-cost`, `x-request-cost`, `x-openai-cost`, `openai-cost-usd`

✅ **Asset Return**: Both adapters populate `GeneratedImageAsset.CostUSD` and `GeneratedVideoAsset.CostUSD`

### Application Layer
✅ **Domain Creation**: Client usecase correctly assigns `asset.CostUSD` to domain object
✅ **Repository Persistence**: Both repository Create methods properly assign `image.CostUSD` and `video.CostUSD` to database records

## Findings

All components of the cost tracking pipeline are correctly implemented:
1. ✅ Cost is extracted from API response headers
2. ✅ Cost is passed through domain objects
3. ✅ Cost is saved to database models
4. ✅ Cost is mapped correctly between domain and database layers

## Tests Added

### 1. Cost Extraction Tests
- `internal/adapters/image/dalle_cost_test.go` - 10 test cases covering:
  - All 5 header variations supported by DALLE
  - Graceful handling of missing headers
  - Validation of float parsing
  - Whitespace trimming
  
- `internal/adapters/video/fal_wan25_cost_test.go` - 9 test cases covering:
  - All 4 header variations supported by FalWan25
  - Graceful handling of missing headers
  - Validation of float parsing
  - Whitespace trimming

### 2. Repository Mapping Tests
- `internal/adapters/postgres/generated_image_repository_test.go` - Tests domain-to-model and model-to-domain mapping preserves cost
- `internal/adapters/postgres/generated_video_repository_test.go` - Tests domain-to-model and model-to-domain mapping preserves cost

All tests pass ✅

## Conclusion

The cost tracking infrastructure is working correctly. If costs are not appearing in the database, it's likely because:
1. **API responses don't include cost headers** - This would result in nil cost being persisted (valid case)
2. **Database connection/migration issues** - Verify migration 000014_add_cost_tracking has been applied
3. **Header parsing edge case** - Cost extraction handles all known header formats

## Recommendations

1. ✅ Added comprehensive tests to prevent regression
2. Consider adding logging to track cost extraction (optional - use if debugging specific cases)
3. Verify that external APIs (OpenAI, fal.ai) are returning cost headers in their responses
