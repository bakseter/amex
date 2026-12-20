// components/inline-select.tsx
import { useEffect, useRef, useState } from 'react';

interface Option {
    value: string;
    label: string;
    color?: string;
}

const InlineSelect = ({
    value,
    options,
    onChange,
    color,
    disabled = false,
    label,
}: {
    value: string;
    options: Option[];
    onChange: (value: string) => void;
    color?: string;
    disabled?: boolean;
    label: string;
}) => {
    const [open, setOpen] = useState(false);
    const [position, setPosition] = useState({ top: 0, left: 0 });
    const containerRef = useRef<HTMLDivElement>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);

    useEffect(() => {
        if (!open) {
            return;
        }

        const closeOnOutsideClick = (event: MouseEvent) => {
            if (
                containerRef.current &&
                !containerRef.current.contains(event.target as Node)
            ) {
                setOpen(false);
            }
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                setOpen(false);
            }
        };
        const closeOnScroll = () => {
            setOpen(false);
        };

        document.addEventListener('mousedown', closeOnOutsideClick);
        document.addEventListener('keydown', closeOnEscape);
        window.addEventListener('scroll', closeOnScroll, true);
        window.addEventListener('resize', closeOnScroll);

        return () => {
            document.removeEventListener('mousedown', closeOnOutsideClick);
            document.removeEventListener('keydown', closeOnEscape);
            window.removeEventListener('scroll', closeOnScroll, true);
            window.removeEventListener('resize', closeOnScroll);
        };
    }, [open]);

    const selected = options.find((option) => option.value === value) ?? {
        value,
        label: value,
        color,
    };

    const toggle = () => {
        if (!open && buttonRef.current) {
            const rect = buttonRef.current.getBoundingClientRect();
            setPosition({ top: rect.bottom + 4, left: rect.left });
        }
        setOpen((current) => !current);
    };

    return (
        <div ref={containerRef} className="relative inline-block">
            <button
                ref={buttonRef}
                type="button"
                aria-label={label}
                aria-haspopup="listbox"
                aria-expanded={open}
                disabled={disabled}
                onClick={toggle}
                style={{ color: selected.color ?? color }}
                className="flex max-w-[180px] items-center gap-1 rounded-md border border-transparent bg-transparent px-1.5 py-1 hover:bg-surface focus:border-accent focus:outline-none disabled:cursor-wait disabled:opacity-60"
            >
                <span className="truncate">{selected.label}</span>
                <span className="text-[10px] text-muted2">▾</span>
            </button>
            {open && (
                <div
                    role="listbox"
                    style={{
                        position: 'fixed',
                        top: position.top,
                        left: position.left,
                        minWidth: buttonRef.current?.offsetWidth,
                    }}
                    className="z-50 overflow-hidden rounded-md border border-border2 bg-bg py-1 shadow-lg"
                >
                    {options.map((option) => (
                        <button
                            key={option.value}
                            type="button"
                            role="option"
                            aria-selected={option.value === value}
                            onClick={() => {
                                onChange(option.value);
                                setOpen(false);
                            }}
                            style={{
                                color: option.color,
                            }}
                            className={`block w-full truncate px-2.5 py-1 text-left text-sm hover:bg-surface2 ${
                                option.value === value ? 'bg-surface' : ''
                            }`}
                        >
                            {option.label}
                        </button>
                    ))}
                </div>
            )}
        </div>
    );
};

export default InlineSelect;
