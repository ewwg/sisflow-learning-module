
import React from "react";
import {
    Heading,
    Text,
    Image,
    Button,
    SingleChoice,
    MultiChoice,
    TrueFalse,
    TextInput,
    Ordering,
    Matching,
    ImageChoice,
    PhotoSingleChoice,
    ImageHotspot,
} from "./elements";

import TheoryTimeline from "./rich/TheoryTimeline";
import ColorPaletteQuiz from "./rich/ColorPaletteQuiz";
import FillintheBlank from "./rich/FillintheBlank";
import { shouldShowLearningButton } from "./buttonVisibility";
export default function ElementRenderer({
    elements = [],
    evaluation = null,
    behavior = null,
    attempts = 0,
    onAction,
    telemetryContext = {},
}) {
    if (elements.length === 0) return null;

    const body = [];
    const buttons = [];

    for (const el of elements) {
        if (el.type === "button") buttons.push(el);
        else body.push(el);
    }

    const visibleButtons = buttons.filter((el) =>
        shouldShowLearningButton(el?.properties?.data, evaluation)
    );

    return (
        <>
            {body.map((el) => (
                <Element
                    key={el.id}
                    element={el}
                    evaluation={scopeEvaluation(evaluation, el.id)}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            ))}

            {visibleButtons.length > 0 && (
                <div className="learning-actions">
                    {visibleButtons.map((el) => (
                        <Element
                            key={el.id}
                            element={el}
                            evaluation={null}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={onAction}
                            telemetryContext={telemetryContext}
                        />
                    ))}
                </div>
            )}
        </>
    );
}

function scopeEvaluation(evaluation, elementId) {
    if (!evaluation) return null;
    if (!evaluation.elementId) return evaluation;
    return evaluation.elementId === elementId ? evaluation : null;
}

function Element({ element, evaluation, behavior, attempts, onAction, telemetryContext = {} }) {
    const data = element?.properties?.data ?? {};
    const props = element?.properties ?? {};
    const id = element.id;

    // props содержит data и всё, что задано в screen.elements[].props
    // (variant, level, columns, rows, layout, aspect, rounded, disabled).

    switch (element?.type) {
        case "heading":
            return (
                <Heading
                    id={id}
                    data={data}
                    level={props.level}
                />
            );
        case "text":
            return <Text id={id} data={data} />;
        case "image":
            return (
                <Image
                    id={id}
                    data={data}
                    aspect={props.aspect}
                    rounded={props.rounded}
                />
            );
        case "button":
            return (
                <Button
                    id={id}
                    data={data}
                    variant={props.variant}
                    disabled={props.disabled}
                    onAction={onAction}
                />
            );
        case "single_choice":
            // The course builder's scr-exercise template uses one stable task
            // element. The exercise's actual renderer is selected from data.type,
            // so generated text_input and image_choice questions are not forced
            // through the single-choice UI.
            switch (data?.type) {
                case "text_input":
                    return (
                        <TextInput
                            id={id}
                            data={data}
                            rows={props.rows}
                            evaluation={evaluation}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={onAction}
                            telemetryContext={telemetryContext}
                        />
                    );
                case "photo_single_choice":
                    return (
                        <PhotoSingleChoice
                            id={id}
                            data={data}
                            columns={props.columns}
                            config={props}
                            evaluation={evaluation}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={onAction}
                            telemetryContext={telemetryContext}
                        />
                    );
                case "image_choice":
                    return (
                        <ImageChoice
                            id={id}
                            data={data}
                            columns={props.columns}
                            evaluation={evaluation}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={onAction}
                            telemetryContext={telemetryContext}
                        />
                    );
                default:
                    return (
                        <SingleChoice
                            id={id}
                            data={data}
                            evaluation={evaluation}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={onAction}
                            telemetryContext={telemetryContext}
                        />
                    );
            }
        case "multi_choice":
            return (
                <MultiChoice
                    id={id}
                    data={data}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "true_false":
            return (
                <TrueFalse
                    id={id}
                    data={data}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "text_input":
            return (
                <TextInput
                    id={id}
                    data={data}
                    rows={props.rows}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "ordering":
            return (
                <Ordering
                    id={id}
                    data={data}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "matching":
            return (
                <Matching
                    id={id}
                    data={data}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "image_choice":
            return (
                <ImageChoice
                    id={id}
                    data={data}
                    columns={props.columns}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "image_hotspot":
            return (
                <ImageHotspot
                    id={id}
                    data={data}
                    evaluation={evaluation}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "theory-timeline":
            return <TheoryTimeline id={id} data={data} />;
        case "photo-color-palette":
            return (
                <ColorPaletteQuiz
                    id={id}
                    data={data}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        case "fill-in-the-blank":
            return (
                <FillintheBlank
                    id={id}
                    data={data}
                    behavior={behavior}
                    attempts={attempts}
                    onAction={onAction}
                    telemetryContext={telemetryContext}
                />
            );
        default:
            return null;
    }
}