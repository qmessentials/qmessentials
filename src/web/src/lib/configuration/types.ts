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
