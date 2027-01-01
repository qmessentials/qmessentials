package repositories

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/qmessentials/qmessentials/configuration/models"
)

type ProductRepository interface {
	GetByPartNumber(ctx context.Context, partNumber string) (*models.Product, error)
	GetMetadataByPartNumber(ctx context.Context, partNumber string) (*models.ProductMetadata, error)
	ListProducts(ctx context.Context, activeOnly bool) ([]models.Product, error)
	ListActiveTestConfigurations(ctx context.Context, partNumber string) ([]models.ProductTestConfiguration, error)
	// UpdateProduct sets a product's name and parser, removing the parser if it
	// is nil. It returns sql.ErrNoRows for an unknown product.
	UpdateProduct(ctx context.Context, partNumber, productName string, parser *models.Parser) error
}

// UpdateProduct implements ProductRepository.
func (r *ProductRepositoryPG) UpdateProduct(ctx context.Context, partNumber, productName string,
	parser *models.Parser) error {
	var parserType, selector, schema *string
	if parser != nil {
		text := string(parser.Schema)
		parserType, selector, schema = &parser.Type, &parser.Selector, &text
	}
	result, err := r.db.ExecContext(ctx, `
		update products
		set product_name = $2, metadata_type = $3, metadata_selector = $4,
			metadata_schema = $5, updated_at = now()
		where part_number = $1`, partNumber, productName, parserType, selector, schema)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return sql.ErrNoRows
	}
	return nil
}

type ProductRepositoryPG struct {
	db      *sql.DB
	typeMap *pgtype.Map
}

func NewProductRepositoryPG(db *sql.DB) *ProductRepositoryPG {
	return &ProductRepositoryPG{db, pgtype.NewMap()}
}

func (r *ProductRepositoryPG) ListProducts(ctx context.Context, activeOnly bool) ([]models.Product, error) {
	rows, err := r.db.QueryContext(ctx, `
		select id, part_number, product_name, is_active from products
		where (not $1 or is_active)
		order by part_number`, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := make([]models.Product, 0)
	for rows.Next() {
		var product models.Product
		if err := rows.Scan(&product.ID, &product.PartNumber, &product.ProductName, &product.IsActive); err != nil {
			return nil, err
		}
		product.ProductTestConfigurations = []models.ProductTestConfiguration{}
		products = append(products, product)
	}
	return products, rows.Err()
}

func (r *ProductRepositoryPG) GetMetadataByPartNumber(ctx context.Context, partNumber string) (*models.ProductMetadata, error) {
	row := r.db.QueryRowContext(ctx, `
		select id, part_number, metadata_type, metadata_selector, metadata_schema
		from products
		where part_number = $1`, partNumber)

	var productID int
	var metadata models.ProductMetadata
	// database/sql cannot scan a null into json.RawMessage.
	var schema []byte
	if err := row.Scan(
		&productID,
		&metadata.PartNumber,
		&metadata.MetadataType,
		&metadata.MetadataSelector,
		&schema,
	); err != nil {
		return nil, err
	}
	metadata.MetadataSchema = schema

	rows, err := r.db.QueryContext(ctx, `
		select metadata_key, value_type
		from product_metadata_definitions
		where product_id = $1
		  and is_active
		order by metadata_key`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	metadata.Definitions = make([]models.ProductMetadataDefinition, 0)
	for rows.Next() {
		var definition models.ProductMetadataDefinition
		if err = rows.Scan(&definition.MetadataKey, &definition.ValueType); err != nil {
			return nil, err
		}
		metadata.Definitions = append(metadata.Definitions, definition)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return &metadata, nil
}

func (r *ProductRepositoryPG) GetByPartNumber(ctx context.Context, partNumber string) (*models.Product, error) {
	row := r.db.QueryRowContext(ctx, "select id, part_number, product_name, is_active from products where part_number = $1", partNumber)
	var product models.Product
	err := row.Scan(&product.ID, &product.PartNumber, &product.ProductName, &product.IsActive)
	if err != nil {
		return nil, err
	}
	product.ProductTestConfigurations, err = r.getProductTestConfigurations(ctx, product.ID)
	if err != nil {
		return nil, err
	}
	return &product, nil
}

func (r *ProductRepositoryPG) getProductTestConfigurations(ctx context.Context, productId int) ([]models.ProductTestConfiguration, error) {
	rows, err := r.db.QueryContext(ctx, "select id, product_id, test_id, product_test_sequence, coalesce(specific_modifiers, '{}'::text[]) as specific_modifiers, unit, decimal_places, min_value, max_value, is_active, created_at, updated_at from product_test_configurations where product_id = $1", productId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var productTestConfigurations []models.ProductTestConfiguration
	for rows.Next() {
		var productTestConfiguration models.ProductTestConfiguration
		err = rows.Scan(&productTestConfiguration.ID, &productTestConfiguration.ProductID, &productTestConfiguration.TestID, &productTestConfiguration.ProductTestSequence, r.typeMap.SQLScanner(&productTestConfiguration.SpecificModifiers), &productTestConfiguration.Unit, &productTestConfiguration.DecimalPlaces, &productTestConfiguration.MinValue, &productTestConfiguration.MaxValue, &productTestConfiguration.IsActive, &productTestConfiguration.CreatedAt, &productTestConfiguration.UpdatedAt)
		if err != nil {
			return nil, err
		}
		productTestConfigurations = append(productTestConfigurations, productTestConfiguration)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	testIds := make([]int, 0)
	for _, productTestConfiguration := range productTestConfigurations {
		testIds = append(testIds, productTestConfiguration.TestID)
	}
	tests, err := r.getTests(ctx, testIds)
	if err != nil {
		return nil, err
	}
	testsById := make(map[int]models.Test)
	for _, test := range tests {
		testsById[test.ID] = test
	}
	for i := range productTestConfigurations {
		test := testsById[productTestConfigurations[i].TestID]
		productTestConfigurations[i].Test = &test
	}
	return productTestConfigurations, nil
}

func (r *ProductRepositoryPG) getTests(ctx context.Context, testIds []int) ([]models.Test, error) {
	rows, err := r.db.QueryContext(ctx, `select id, test_name, canonical_test_name, coalesce(test_unit_category, '') as test_unit_category, coalesce(documentation_references, '{}'::text[]) as documentation_references, are_modifiers_allowed, is_active, created_at, updated_at,
			array(
				select m.modifier from test_allowed_modifiers as m
				where m.test_id = tests.id and m.is_active and tests.are_modifiers_allowed
				order by m.modifier
			) as allowed_modifiers
		from tests where id = any($1)`, testIds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tests []models.Test
	for rows.Next() {
		var test models.Test
		err = rows.Scan(&test.ID, &test.TestName, &test.CanonicalTestName, &test.TestUnitCategory, r.typeMap.SQLScanner(&test.DocumentationReferences), &test.AreModifiersAllowed, &test.IsActive, &test.CreatedAt, &test.UpdatedAt,
			r.typeMap.SQLScanner(&test.AllowedModifiers))
		if err != nil {
			return nil, err
		}
		tests = append(tests, test)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tests, nil
}

// ListActiveTestConfigurations returns a product's active configurations of
// active tests. It returns sql.ErrNoRows when the product does not exist.
func (r *ProductRepositoryPG) ListActiveTestConfigurations(ctx context.Context, partNumber string) ([]models.ProductTestConfiguration, error) {
	var productID int
	if err := r.db.QueryRowContext(ctx, "select id from products where part_number = $1", partNumber).Scan(&productID); err != nil {
		return nil, err
	}
	configurations, err := r.getProductTestConfigurations(ctx, productID)
	if err != nil {
		return nil, err
	}
	active := make([]models.ProductTestConfiguration, 0, len(configurations))
	for _, configuration := range configurations {
		if configuration.IsActive && configuration.Test.IsActive {
			active = append(active, configuration)
		}
	}
	slices.SortFunc(active, func(a, b models.ProductTestConfiguration) int {
		return cmp.Compare(a.ProductTestSequence, b.ProductTestSequence)
	})
	return active, nil
}
