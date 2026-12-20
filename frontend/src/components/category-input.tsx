// components/category-input.tsx
import { useEffect, useId, useRef, useState } from 'react';

const CategoryInput = ({
    value,
    suggestions,
    onChange,
    tone = 'default',
    disabled = false,
}: {
    value: string;
    suggestions: string[];
    onChange: (value: string) => void;
    tone?: 'default' | 'attention';
    disabled?: boolean;
}) => {
    const listId = useId();
    const [draft, setDraft] = useState(value);
    const cancelling = useRef(false);

    useEffect(() => {
        setDraft(value);
    }, [value]);

    const commit = () => {
        if (cancelling.current) {
            cancelling.current = false;
            setDraft(value);
            return;
        }

        const next = draft.trim();

        if (next === '' || next === value) {
            setDraft(value);
            return;
        }

        onChange(next);
    };

    return (
        <>
            <input
                aria-label="Category"
                value={draft}
                list={listId}
                disabled={disabled}
                onChange={(event) => {
                    setDraft(event.target.value);
                }}
                onBlur={commit}
                onKeyDown={(event) => {
                    if (event.key === 'Enter') {
                        event.currentTarget.blur();
                    }

                    if (event.key === 'Escape') {
                        cancelling.current = true;
                        setDraft(value);
                        event.currentTarget.blur();
                    }
                }}
                className={`w-36 max-w-[180px] rounded-md border bg-transparent px-1.5 py-1 focus:border-accent focus:outline-none disabled:cursor-wait disabled:opacity-60 ${
                    tone === 'attention'
                        ? 'border-transparent text-danger hover:bg-surface'
                        : 'border-transparent hover:bg-surface'
                }`}
            />
            <datalist id={listId}>
                {suggestions.map((suggestion) => (
                    <option key={suggestion} value={suggestion} />
                ))}
            </datalist>
        </>
    );
};

export default CategoryInput;
