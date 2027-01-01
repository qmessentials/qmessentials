import {apiUrl} from "../api.ts";
import {SubmitTestResultInput} from "./types.ts";

async function requestError(response: Response): Promise<Error> {
    const body = await response.json().catch(() => ({}));
    return new Error(body.error ?? `Request failed (${response.status})`);
}

async function createSample(input: {serialNumber: string; partNumber: string}) {
    const response = await fetch(`${apiUrl}/intake/samples`, {
        method: 'POST', headers: {'Content-Type': 'application/json'}, credentials: 'include', body: JSON.stringify(input),
    });
    if (!response.ok) throw await requestError(response);
    return response.json();
}

async function changeSampleStatus(input: {serialNumber: string; status: string}) {
    const response = await fetch(`${apiUrl}/intake/samples/${encodeURIComponent(input.serialNumber)}/status`, {
        method: 'PATCH', headers: {'Content-Type': 'application/json'}, credentials: 'include', body: JSON.stringify({status: input.status}),
    });
    if (!response.ok) throw await requestError(response);
    return response.json();
}

async function voidSample(input: {serialNumber: string; reason: string; comment: string}) {
    const response = await fetch(`${apiUrl}/intake/samples/${encodeURIComponent(input.serialNumber)}/void`, {
        method: 'POST', headers: {'Content-Type': 'application/json'}, credentials: 'include',
        body: JSON.stringify({reason: input.reason, comment: input.comment}),
    });
    if (!response.ok) throw await requestError(response);
    return response.json();
}

export const sampleMutations = {
    create: () => ({mutationFn: createSample}),
    changeStatus: () => ({mutationFn: changeSampleStatus}),
    void: () => ({mutationFn: voidSample}),
};

// A random (version 4) UUID. crypto.randomUUID only exists on HTTPS and
// localhost, and the app may be served to the shop floor over plain HTTP.
export function newSubmissionId(): string {
    const bytes = crypto.getRandomValues(new Uint8Array(16))
    bytes[6] = (bytes[6] & 0x0f) | 0x40
    bytes[8] = (bytes[8] & 0x3f) | 0x80
    const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
    return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

async function submitTestResult(input: SubmitTestResultInput): Promise<void> {
    const response = await fetch(`${apiUrl}/intake/test-results`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        credentials: 'include',
        body: JSON.stringify(input),
    });
    if (!response.ok) {
        throw await requestError(response);
    }
}

export const testResultMutations = {
    submit: () => ({
        mutationFn: submitTestResult,
    }),
}
