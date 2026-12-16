import type {SubmitTestResultInput, TestResult, TestResultOutcome} from '../../lib/intake/types.ts'

export type RowState =
    | {status: 'accepted'; testResult: number; stored: TestResult | null}
    | {status: 'pending'; testResult: number}
    | {status: 'rejected' | 'failed'; reason: string}
    | {status: 'empty'}

// A result is identified by its test and modifiers, in any order.
export function testKey(canonicalTestName: string, modifiers: string[] | null): string {
    return JSON.stringify([canonicalTestName, ...[...(modifiers ?? [])].sort()])
}

export function rowState(
    key: string,
    results: TestResult[],
    pending: SubmitTestResultInput[],
    outcomes: TestResultOutcome[],
): RowState {
    const stored = results.find(r => !r.voidedAt && testKey(r.canonicalTestName, r.modifiers) === key)
    if (stored) return {status: 'accepted', testResult: stored.testResult, stored}

    const mine = outcomes.filter(o => testKey(o.canonicalTestName, o.modifiers) === key)
    // An accepted outcome can arrive before the sample is loaded again.
    const accepted = mine.find(o => o.status === 'accepted')
    if (accepted) return {status: 'accepted', testResult: accepted.testResult, stored: null}

    const waiting = pending.find(p => testKey(p.canonicalTestName, p.modifiers) === key
        && !mine.some(o => o.submissionId === p.submissionId))
    if (waiting) return {status: 'pending', testResult: waiting.testResult}

    const last = mine[mine.length - 1]
    if (last && last.status !== 'accepted') return {status: last.status, reason: last.reason ?? ''}
    return {status: 'empty'}
}
