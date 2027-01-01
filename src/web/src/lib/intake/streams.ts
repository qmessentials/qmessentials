import {useEffect, useRef, useState} from "react";
import {apiUrl} from "../api.ts";
import {TestResultOutcome} from "./types.ts";

const reconnectDelay = 5000

// Outcomes are pushed by the server, so this subscribes rather than fetches.
// It lists this user's outcomes for one sample, oldest first. Callers remount
// (key by serial number) when the sample changes.
export function useTestResultOutcomes(serialNumber: string, onAccepted: () => void, enabled: boolean) {
    const [outcomes, setOutcomes] = useState<TestResultOutcome[]>([])
    const [connected, setConnected] = useState(true)
    const accepted = useRef(onAccepted)

    useEffect(() => {
        accepted.current = onAccepted
    }, [onAccepted])

    useEffect(() => {
        if (!enabled) return
        let source: EventSource
        let timer: ReturnType<typeof setTimeout>
        const connect = () => {
            source = new EventSource(
                `${apiUrl}/intake/test-result-outcomes?serialNumber=${encodeURIComponent(serialNumber)}`,
                {withCredentials: true},
            )
            source.onopen = () => setConnected(true)
            source.onmessage = event => {
                const outcome = JSON.parse(event.data) as TestResultOutcome
                // Reconnecting can replay outcomes, so keep one per submission.
                setOutcomes(current => [...current.filter(o => o.submissionId !== outcome.submissionId), outcome])
                if (outcome.status === 'accepted') accepted.current()
            }
            source.onerror = () => {
                setConnected(false)
                // The browser retries dropped streams itself, but gives up after
                // an error response such as a restarting service.
                if (source.readyState === EventSource.CLOSED) timer = setTimeout(connect, reconnectDelay)
            }
        }
        connect()
        return () => {
            clearTimeout(timer)
            source.close()
        }
    }, [serialNumber, enabled])

    return {outcomes, connected}
}
