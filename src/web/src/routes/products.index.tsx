import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { productQueries } from '@/lib/configuration/queries.ts'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

export const Route = createFileRoute('/products/')({
  component: Products,
})

function Products() {
  const { data: products, error, isPending } = useQuery(productQueries.all(false))
  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-12">
      <h1 className="mb-8 text-4xl font-bold text-gray-900 dark:text-white">Products</h1>
      {isPending && <p className="text-sm text-gray-500">Loading products…</p>}
      {error && <p role="alert" className="text-red-600">{error.message}</p>}
      {products?.length === 0 && <p className="text-gray-600 dark:text-gray-400">There are no products.</p>}
      {!!products?.length && (
        <div className="bg-white dark:bg-gray-800 rounded-xl shadow p-8 border border-gray-200 dark:border-gray-700">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Part Number</TableHead>
                <TableHead>Name</TableHead>
                <TableHead>Active</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {products.map(product => (
                <TableRow key={product.id}>
                  <TableCell>
                    <Link to="/products/$partNumber" params={{ partNumber: product.partNumber }}
                      className="text-primary hover:underline font-medium">
                      {product.partNumber}
                    </Link>
                  </TableCell>
                  <TableCell>{product.productName}</TableCell>
                  <TableCell>{product.isActive ? 'Yes' : 'No'}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  )
}
