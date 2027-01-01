import { createFileRoute, Link } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button.tsx'
import { Input } from '@/components/ui/input.tsx'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field.tsx'
import { SerialCheckResult } from '@/components/SerialCheckResult.tsx'
import { parserQueries, productKeys, productQueries } from '@/lib/configuration/queries.ts'
import { productMutations } from '@/lib/configuration/mutations.ts'
import type { Parser, Product } from '@/lib/configuration/types.ts'

export const Route = createFileRoute('/products/$partNumber')({
  component: EditProduct,
})

const exampleSchema = `{
  "type": "object",
  "properties": {
    "type": {"type": "string"},
    "model": {"type": "string"}
  },
  "required": ["type", "model"]
}`

const textareaClass = 'w-full rounded-md border border-input bg-transparent p-3 font-mono text-sm'

function parseJson(text: string): { value: unknown; error?: string } {
  try {
    return { value: JSON.parse(text) }
  } catch {
    return { value: null, error: 'The schema is not valid JSON.' }
  }
}

function EditProduct() {
  const { partNumber } = Route.useParams()
  const product = useQuery(productQueries.product(partNumber))
  const parser = useQuery(parserQueries.parser(partNumber))
  const error = product.error ?? parser.error
  return (
    <div className="max-w-3xl mx-auto px-4 sm:px-6 lg:px-8 py-6">
      <Link to="/products" className="text-sm text-primary hover:underline">All products</Link>
      <h1 className="mb-4 text-2xl font-bold text-gray-900 dark:text-white">Edit Product: {partNumber}</h1>
      {error && <p role="alert" className="text-red-600">{error.message}</p>}
      {!error && (product.isPending || parser.isPending) && <p className="text-sm text-gray-500">Loading product…</p>}
      {product.data && parser.data !== undefined &&
        <ProductForm key={partNumber} product={product.data} parser={parser.data} />}
    </div>
  )
}

function ProductForm({ product, parser }: { product: Product; parser: Parser | null }) {
  const queryClient = useQueryClient()
  const [name, setName] = useState(product.productName)
  const [parses, setParses] = useState(parser !== null)
  const [selector, setSelector] = useState(parser?.selector ?? '')
  const [schema, setSchema] = useState(parser ? JSON.stringify(parser.schema, null, 2) : exampleSchema)
  const [sample, setSample] = useState('')

  const save = useMutation({
    ...productMutations.update(),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: productKeys.product(product.partNumber) })
      queryClient.invalidateQueries({ queryKey: productKeys.all(false) })
      queryClient.invalidateQueries({ queryKey: productKeys.all(true) })
      queryClient.invalidateQueries({ queryKey: parserQueries.parser(product.partNumber).queryKey })
    },
  })
  const parsedSchema = parseJson(schema)
  const schemaError = parses ? parsedSchema.error : undefined

  // Nothing is judged while it is being typed: the sample is tried, and the
  // schema's error shown, when a field is left. The sample is tried against the
  // form as it stands, saved or not.
  const [settled, setSettled] = useState(true)
  const serialNumber = sample.trim()
  const ready = settled && parses && selector !== '' && serialNumber !== '' && !parsedSchema.error
  const test = useQuery({
    ...parserQueries.test({ selector, schema: parsedSchema.value, serialNumber }),
    enabled: ready,
  })
  const settle = () => setSettled(true)
  const edit = (set: (value: string) => void) => (e: { target: { value: string } }) => {
    set(e.target.value)
    setSettled(false)
  }

  return (
    <form className="space-y-6 rounded-md border border-gray-200 dark:border-gray-700 bg-white dark:bg-gray-800 p-8 text-gray-900 dark:text-white"
      onChange={() => save.reset()}
      onSubmit={e => {
        e.preventDefault()
        if (schemaError) return
        save.mutate({
          partNumber: product.partNumber,
          productName: name,
          parser: parses ? { type: 'regex', selector, schema: parsedSchema.value } : null,
        })
      }}>
      <Field>
        <FieldLabel htmlFor="productName">Name</FieldLabel>
        <Input id="productName" value={name} onChange={e => setName(e.target.value)} required />
      </Field>
      <label className="flex items-center gap-2">
        <input type="checkbox" checked={parses} onChange={e => setParses(e.target.checked)} />
        Parse serial numbers
      </label>
      {parses && <>
        <Field>
          <FieldLabel htmlFor="selector">Regular expression</FieldLabel>
          <Input id="selector" value={selector} onChange={edit(setSelector)} onBlur={settle} required
            className="font-mono" placeholder="(?<type>[A-Z]+)-(?<model>\d+)-\d+" spellCheck={false} />
          <FieldDescription>
            Must match the whole serial number. Each named group, such as (?&lt;model&gt;…), becomes a value.
          </FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="schema">JSON Schema</FieldLabel>
          <textarea id="schema" className={textareaClass} rows={10} value={schema}
            onChange={edit(setSchema)} onBlur={settle} spellCheck={false} />
          <FieldDescription>
            Declare every named group. Values listed under "required" must be present.
          </FieldDescription>
          {settled && schemaError && <p role="alert" className="text-sm text-red-600">{schemaError}</p>}
        </Field>
        <Field>
          <FieldLabel htmlFor="sample">Try a sample serial number</FieldLabel>
          <Input id="sample" value={sample} onChange={edit(setSample)} onBlur={settle} className="font-mono"
            // Enter tries the serial number; it should not save the product.
            onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); settle() } }} />
          {ready && <SerialCheckResult check={test.data} />}
          {ready && test.error && <p role="alert" className="text-sm text-red-600">{test.error.message}</p>}
        </Field>
      </>}
      <Button type="submit" disabled={save.isPending || !!schemaError}>Save product</Button>
      {save.error && <p role="alert" className="text-red-600">{save.error.message}</p>}
      {save.isSuccess && <p role="status">Saved. Existing samples are not changed.</p>}
    </form>
  )
}
