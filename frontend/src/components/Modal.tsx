import { createContext, useContext, useEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';

interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  width?: string;
}

const FOCUSABLE_SELECTOR =
  'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

interface ModalStackEntry {
  id: symbol;
  depth: number;
  order: number;
}

const ModalDepthContext = createContext(0);
let modalOrderSeq = 0;
let openModalStack: ModalStackEntry[] = [];
const stackSubscribers = new Set<() => void>();
let savedBodyOverflow: string | null = null;

function notifyModalStack() {
  stackSubscribers.forEach((fn) => fn());
}

function syncBackgroundInert(hasOpenModals: boolean) {
  const shell = document.getElementById('app-shell');
  if (!shell) return;
  if (hasOpenModals) {
    shell.setAttribute('inert', '');
  } else {
    shell.removeAttribute('inert');
  }
}

export function registerModal(id: symbol, depth: number) {
  const without = openModalStack.filter((e) => e.id !== id);
  if (without.length === 0) {
    savedBodyOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    syncBackgroundInert(true);
  }
  without.push({ id, depth, order: ++modalOrderSeq });
  without.sort((a, b) => (a.depth !== b.depth ? a.depth - b.depth : a.order - b.order));
  openModalStack = without;
  notifyModalStack();
}

export function unregisterModal(id: symbol) {
  const next = openModalStack.filter((e) => e.id !== id);
  if (next.length === openModalStack.length) return;
  openModalStack = next;
  if (openModalStack.length === 0) {
    syncBackgroundInert(false);
    if (savedBodyOverflow !== null) {
      document.body.style.overflow = savedBodyOverflow;
      savedBodyOverflow = null;
    }
  }
  notifyModalStack();
}

function getModalStackIndex(id: symbol): number {
  return openModalStack.findIndex((e) => e.id === id);
}

function isTopMostModal(id: symbol): boolean {
  return openModalStack.length > 0 && openModalStack[openModalStack.length - 1].id === id;
}

export default function Modal({ open, onClose, title, children, width = 'max-w-lg' }: ModalProps) {
  const parentDepth = useContext(ModalDepthContext);
  const overlayRef = useRef<HTMLDivElement>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  const mouseDownOnBackdropRef = useRef(false);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const modalIdRef = useRef<symbol | null>(null);
  if (!modalIdRef.current) {
    modalIdRef.current = Symbol('modal');
  }
  const [stackIndex, setStackIndex] = useState(0);
  const titleId = useId();

  useEffect(() => {
    const id = modalIdRef.current!;
    const syncIndex = () => {
      const idx = getModalStackIndex(id);
      setStackIndex(idx >= 0 ? idx : parentDepth);
    };
    stackSubscribers.add(syncIndex);
    if (!open) {
      unregisterModal(id);
      return () => {
        stackSubscribers.delete(syncIndex);
      };
    }

    const prevFocus = document.activeElement as HTMLElement | null;
    registerModal(id, parentDepth);
    syncIndex();

    const focusTimer = window.setTimeout(() => {
      if (!isTopMostModal(id)) return;
      const container = dialogRef.current;
      if (!container) return;
      const focusables = container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR);
      const preferred =
        Array.from(focusables).find(
          (el) => el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT'
        ) || focusables[0];
      preferred?.focus();
    }, 10);

    const handleKeyDown = (e: KeyboardEvent) => {
      if (!isTopMostModal(id)) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onCloseRef.current();
        return;
      }
      if (e.key === 'Tab' && dialogRef.current) {
        const nodes = Array.from(dialogRef.current.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR));
        if (nodes.length === 0) return;
        const first = nodes[0];
        const last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      }
    };

    document.addEventListener('keydown', handleKeyDown, true);
    return () => {
      window.clearTimeout(focusTimer);
      document.removeEventListener('keydown', handleKeyDown, true);
      stackSubscribers.delete(syncIndex);
      unregisterModal(id);
      if (prevFocus && typeof prevFocus.focus === 'function') {
        prevFocus.focus();
      }
    };
  }, [open, parentDepth]);

  if (!open) return null;

  return createPortal(
    <div
      ref={overlayRef}
      style={{ zIndex: 80 + Math.max(parentDepth, stackIndex) * 10 }}
      className="!m-0 fixed inset-0 flex items-center justify-center bg-[#0F172A]/60 backdrop-blur-[2px] wails-no-drag"
      onMouseDown={(e) => {
        mouseDownOnBackdropRef.current = e.target === overlayRef.current;
      }}
      onClick={(e) => {
        if (
          mouseDownOnBackdropRef.current &&
          e.target === overlayRef.current &&
          isTopMostModal(modalIdRef.current!)
        ) {
          onClose();
        }
        mouseDownOnBackdropRef.current = false;
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className={`${width} w-full bg-app-surface border border-app-border-strong rounded-xl shadow-2xl mx-4`}
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-app-border">
          <h2 id={titleId} className="text-sm font-semibold text-app-text">
            {title}
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close modal"
            className="w-7 h-7 flex items-center justify-center rounded-md hover:bg-app-hover text-app-muted hover:text-app-text transition-colors"
            title="Close (Esc)"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <ModalDepthContext.Provider value={parentDepth + 1}>
          <div className="p-5 max-h-[82vh] overflow-y-auto">{children}</div>
        </ModalDepthContext.Provider>
      </div>
    </div>,
    document.body
  );
}
