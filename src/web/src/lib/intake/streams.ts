import {useEffect, useRef, useState} from "react";
import {apiUrl} from "../api.ts";
import {TestResultOutcome} from "./types.ts";

const reconnectDelay = 5000

export interface IntakeAvailability {
    ready: boolean
    reason?: string
}

// Outcomes are pushed by the server, so this subscribes rather than fetches.
// It lists this user's outcomes for one sample, oldest first. Callers remount
// (key by serial number) when the sample changes.
export function useTestResultOutcomes(serialNumber: string, onAccepted: () => void) {
    const [outcomes, setOutcomes] = useState<TestResultOutcome[]>([])
    const [connected, setConnected] = useState(false)
    const [availability, setAvailability] = useState<IntakeAvailability>({
        ready: false, reason: 'Connecting to result updates',
    })
    const accepted = useRef(onAccepted)

    useEffect(() => {
        accepted.current = onAccepted
    }, [onAccepted])

    useEffect(() => {
        let source: EventSource
        let timer: ReturnType<typeof setTimeout>
        const connect = () => {
            const nextSource = new EventSource(
                `${apiUrl}/intake/test-result-outcomes?serialNumber=${encodeURIComponent(serialNumber)}`,
                {withCredentials: true},
            )
            source = nextSource
            nextSource.onopen = () => {
                if (source === nextSource) setConnected(true)
            }
            nextSource.addEventListener('intake-status', event => {
                if (source !== nextSource) return
                setAvailability(JSON.parse((event as MessageEvent).data) as IntakeAvailability)
            })
            nextSource.onmessage = event => {
                if (source !== nextSource) return
                const outcome = JSON.parse(event.data) as TestResultOutcome
                // Reconnecting can replay outcomes, so keep one per submission.
                setOutcomes(current => [...current.filter(o => o.submissionId !== outcome.submissionId), outcome])
                if (outcome.status === 'accepted') accepted.current()
            }
            nextSource.onerror = () => {
                if (source !== nextSource) return
                setConnected(false)
                setAvailability({ready: false, reason: 'Result updates are disconnected'})
                // The browser retries dropped streams itself, but gives up after
                // an error response such as a restarting service.
                if (nextSource.readyState === EventSource.CLOSED) timer = setTimeout(connect, reconnectDelay)
            }
        }
        connect()
        return () => {
            clearTimeout(timer)
            source.close()
        }
    }, [serialNumber])

    return {outcomes, connected, availability}
}
