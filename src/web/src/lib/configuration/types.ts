export interface Product {
    id: number
    partNumber: string
    productName: string
    isActive: boolean
    productTestConfigurations: ProductTestConfiguration[]
}

export interface Test {
    id: number
    testName: string
    canonicalTestName: string
    documentationReferences: string[]
    isActive: boolean
}

export interface ProductTestConfiguration {
    product: Product
    test: Test
    productTestSequence: number
    specificModifiers: string[]
    unit: string
    decimalPlaces: number
    minValue: number
    maxValue: number
    isCritical: boolean
    isActive: boolean
}

export interface Parser {
    type: 'regex'
    selector: string
    schema: unknown
}

// What parsing a serial number would give, or why it cannot be parsed.
export interface SerialCheck {
    valid: boolean
    error?: string
    metadata?: Record<string, string | number | boolean | null> | null
}
