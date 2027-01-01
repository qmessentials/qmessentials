import {Parser, Product, SerialCheck} from "@/lib/configuration/types.ts";
import {apiUrl} from "@/lib/api.ts";

export const productKeys = {
    all: (activeOnly: boolean) => ['products', {activeOnly}] as const,
    product: (partNumber: string) => ['products', partNumber] as const
}

async function getProducts(activeOnly: boolean): Promise<Product[]> {
    const response = await fetch(`${apiUrl}/config/products?activeOnly=${activeOnly}`, {credentials: 'include'});
    if (!response.ok) throw new Error('Could not load products');
    return response.json();
}

async function getProduct(partNumber: string) : Promise<Product> {
    const response = await fetch(`${apiUrl}/config/products/${encodeURIComponent(partNumber)}`, {credentials: 'include'});
    if (!response.ok) throw new Error('Could not load the product');
    return response.json();
}

export const productQueries = {
    all: (activeOnly = true) => ({
        queryKey: productKeys.all(activeOnly),
        queryFn: () => getProducts(activeOnly),
    }),
    product: (partNumber: string) => ({
        queryKey: productKeys.product(partNumber),
        queryFn: () => getProduct(partNumber),
    }),
}

async function getVoidReasons(): Promise<string[]> {
    const response = await fetch(`${apiUrl}/config/void-reasons`, {credentials: 'include'});
    if (!response.ok) throw new Error('Could not load void reasons');
    return response.json();
}

export const voidReasonQueries = {
    all: () => ({
        queryKey: ['void-reasons'] as const,
        queryFn: getVoidReasons,
    }),
}

async function getParser(partNumber: string): Promise<Parser | null> {
    const response = await fetch(`${apiUrl}/config/products/${encodeURIComponent(partNumber)}/parser`, {credentials: 'include'});
    if (!response.ok) throw new Error('Could not load the parser');
    return (await response.json()).parser;
}

async function testParser(input: {selector: string; schema: unknown; serialNumber: string}): Promise<SerialCheck> {
    const response = await fetch(`${apiUrl}/config/parser-tests`, {
        method: 'POST', headers: {'Content-Type': 'application/json'}, credentials: 'include', body: JSON.stringify(input),
    });
    if (!response.ok) throw new Error('Could not try the parser');
    return response.json();
}

export const parserQueries = {
    parser: (partNumber: string) => ({
        queryKey: ['parser', partNumber] as const,
        queryFn: () => getParser(partNumber),
    }),
    test: (input: {selector: string; schema: unknown; serialNumber: string}) => ({
        queryKey: ['parser-test', input] as const,
        queryFn: () => testParser(input),
    }),
}
