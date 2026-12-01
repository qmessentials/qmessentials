export const apiUrl = new URL(import.meta.env.VITE_API_URL)

export async function logOut () {
    const response = await fetch(`${apiUrl}/logout`, {method: 'POST', credentials: 'include'})
    if (!response.ok) throw new Error('Logout failed')
}

export async function logIn (credentials: { userId: string; password: string }) {

    const response = await fetch(`${apiUrl}/login`, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
        },
        body: JSON.stringify(credentials),
        credentials: 'include',
    })

    if (!response.ok) {
        throw new Error('Login failed')
    }

    return response.json() as Promise<{userId: string; passwordChangeRequired: boolean}>
}

export async function changePassword(input: {userId: string; oldPassword: string; newPassword: string}) {
    const response = await fetch(`${apiUrl}/change-password`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(input),
        credentials: 'include',
    })
    if (!response.ok) {
        const result = await response.json().catch(() => ({}))
        throw new Error(result.error || 'Password change failed')
    }
}
