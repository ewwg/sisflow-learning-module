import React, { createContext, useContext, useMemo, useState } from "react";

const LearningContext = createContext(null);

export function LearningProvider({ children }) {
    const [unit, setUnit] = useState(null);
    const [courseID, setCourseID] = useState(null);
    const [headerOverride, setHeaderOverride] = useState(null);

    const value = useMemo(
        () => ({
            unit,
            courseID,
            headerOverride,
            setUnit,
            setCourseID,
            setHeaderOverride,
        }),
        [unit, courseID, headerOverride]
    );

    return (
        <LearningContext.Provider value={value}>
            {children}
        </LearningContext.Provider>
    );
}

export function useLearning() {
    return useContext(LearningContext);
}