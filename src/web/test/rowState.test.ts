import assert from 'node:assert/strict'
import {test} from 'node:test'
import {rowState, testKey} from '../src/routes/testing/-rowState.ts'
import type {TestResult, TestResultOutcome} from '../src/lib/intake/types.ts'

const key = testKey('width', ['top', 'left'])
const waiting = {submissionId: 'a', serialNumber: 'S1', canonicalTestName: 'width', modifiers: ['left', 'top'], testResult: 1}
const outcome = (submissionId: string, status: TestResultOutcome['status'], reason?: string): TestResultOutcome => ({
    submissionId, status, reason, serialNumber: 'S1', canonicalTestName: 'width', modifiers: ['left', 'top'],
    testResult: 1, submittedBy: 'tech', occurredAt: '2026-01-01T00:00:00Z',
})

test('a row is pending until its own outcome arrives', () => {
    assert.equal(rowState(key, [], [waiting], []).status, 'pending')
    assert.equal(rowState(key, [], [waiting], [outcome('earlier', 'rejected', 'x')]).status, 'pending')
    assert.deepEqual(rowState(key, [], [waiting], [outcome('a', 'rejected', 'Too late')]),
        {status: 'rejected', reason: 'Too late'})
    assert.equal(rowState(key, [], [waiting], [outcome('a', 'accepted')]).status, 'accepted')
})

test('a stored result wins over later rejections, unless voided', () => {
    const stored = {canonicalTestName: 'width', modifiers: ['left', 'top'], testResult: 2, voidedAt: null} as TestResult
    assert.equal(rowState(key, [stored], [], [outcome('b', 'rejected')]).status, 'accepted')
    assert.equal(rowState(key, [{...stored, voidedAt: new Date()}], [], []).status, 'empty')
})

test('results for other modifiers do not fill the row', () => {
    const other = {canonicalTestName: 'width', modifiers: ['top'], testResult: 2, voidedAt: null} as TestResult
    assert.equal(rowState(key, [other], [], []).status, 'empty')
})
