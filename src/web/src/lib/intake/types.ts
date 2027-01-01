export interface Sample {
    id: number
    partNumber: string
    serialNumber: string
    status: string
    // Parsed from the serial number. Absent if the product had no parser.
    metadata?: Record<string, string | number | boolean | null>
    createdAt: Date
    updatedAt: Date
    testResults?: TestResult[]
    integrity?: 'verified' | 'missing' | 'mismatched' | 'unverifiable'
    // Set only on a voided sample.
    voidedBy?: string
    voidedAt?: string
    voidReason?: string
    voidComment?: string
}

export interface SubmitTestResultInput {
    submissionId: string
    serialNumber: string
    canonicalTestName: string
    modifiers: string[]
    testResult: number
}

export interface TestResultOutcome extends SubmitTestResultInput {
    submittedBy: string
    status: 'accepted' | 'rejected' | 'failed'
    reason?: string
    occurredAt: string
}

export interface TestResult {
    id: string
    serialNumber: string
    partNumber: string
    canonicalTestName: string
    modifiers: string[]
    testResult: number
    unit: string
    decimalPlaces: number
    minValue: number | null
    maxValue: number | null
    hashValue: string
    submittedBy: string | null
    submissionId: string | null
    createdAt: Date
    updatedAt: Date
    integrity?: 'verified' | 'missing' | 'mismatched' | 'unverifiable'
}
