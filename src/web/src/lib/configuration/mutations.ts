import {apiUrl} from "@/lib/api.ts";
import {Parser} from "@/lib/configuration/types.ts";

async function updateProduct(input: {partNumber: string; productName: string; parser: Parser | null}): Promise<void> {
    const response = await fetch(`${apiUrl}/config/products/${encodeURIComponent(input.partNumber)}`, {
        method: 'PUT', headers: {'Content-Type': 'application/json'}, credentials: 'include',
        body: JSON.stringify({productName: input.productName, parser: input.parser}),
    });
    if (!response.ok) {
        const body = await response.json().catch(() => ({}));
        throw new Error(body.error ?? `Request failed (${response.status})`);
    }
}

export const productMutations = {
    update: () => ({mutationFn: updateProduct}),
};
