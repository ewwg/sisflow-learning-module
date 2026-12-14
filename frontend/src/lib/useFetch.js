
import { useCallback, useEffect, useRef, useState } from "react";

/**
 * Общий хук загрузки данных.
 *
 * fetcher(signal) должен возвращать Promise с результатом загрузки.
 *
 * Пример:
 * const loadCourses = useCallback(
 *   (signal) => apiFetch("/api/v1/courses", { signal }),
 *   [],
 * );
 *
 * const { data, loading, error, refetch } = useFetch(loadCourses);
 */
export function useFetch(
    fetcher,
    {
        enabled = true,
        initialData = null,
    } = {},
) {
    const [data, setData] = useState(initialData);
    const [loading, setLoading] = useState(enabled);
    const [error, setError] = useState(null);
    const [reloadKey, setReloadKey] = useState(0);

    const requestIdRef = useRef(0);

    const refetch = useCallback(() => {
        setReloadKey((key) => key + 1);
    }, []);

    useEffect(() => {
        if (!enabled) {
            setLoading(false);
            setError(null);
            return undefined;
        }

        const controller = new AbortController();
        const requestId = ++requestIdRef.current;
        let active = true;

        setLoading(true);
        setError(null);

        Promise.resolve()
            .then(() => fetcher(controller.signal))
            .then((result) => {
                if (!active || requestId !== requestIdRef.current) {
                    return;
                }

                setData(result);
            })
            .catch((err) => {
                if (!active || requestId !== requestIdRef.current) {
                    return;
                }

                if (err?.name === "AbortError") {
                    return;
                }

                setError(err instanceof Error
                    ? err
                    : new Error(String(err)));
            })
            .finally(() => {
                if (!active || requestId !== requestIdRef.current) {
                    return;
                }

                setLoading(false);
            });

        return () => {
            active = false;
            controller.abort();
        };
    }, [fetcher, enabled, reloadKey]);

    return {
        data,
        loading,
        error,
        refetch,
    };
}
