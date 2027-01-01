import type {SerialCheck} from "@/lib/configuration/types.ts";
import {apiUrl} from "../api.ts";
import {Sample} from "./types.ts";

export const sampleKeys  = {
    all: ['samples'] as const,
    sample: (serialNumber: string) => ['samples', serialNumber] as const,
}

async function getSamples() : Promise<Sample[]> {
    const response = await fetch(`${apiUrl}/intake/samples`, {credentials: 'include'});
    if (!response.ok) throw new Error('Could not load samples');
    return response.json();
}

async function getSample(serialNumber: string) : Promise<Sample> {
    const response = await fetch(`${apiUrl}/intake/samples/${encodeURIComponent(serialNumber)}`, {credentials: 'include'});
    if (!response.ok) throw new Error(response.status === 404 ? 'Sample not found' : 'Could not load sample');
    return response.json();
}

export const sampleQueries = {
    all: () => ({
        queryKey: sampleKeys.all,
        queryFn: getSamples,
    }),
    sample: (serialNumber: string) => ({
        queryKey: sampleKeys.sample(serialNumber),
        queryFn: () => getSample(serialNumber),
    }),
}

async function checkSerial(serialNumber: string, partNumber: string): Promise<SerialCheck> {
    const response = await fetch(`${apiUrl}/intake/serial-checks`, {
        method: 'POST', headers: {'Content-Type': 'application/json'}, credentials: 'include',
        body: JSON.stringify({serialNumber, partNumber}),
    });
    if (!response.ok) throw new Error('Could not check the serial number');
    return response.json();
}

export const serialCheckQueries = {
    check: (serialNumber: string, partNumber: string) => ({
        queryKey: ['serial-check', partNumber, serialNumber] as const,
        queryFn: () => checkSerial(serialNumber, partNumber),
        // The product's parser may change between checks.
        staleTime: 0,
    }),
}
