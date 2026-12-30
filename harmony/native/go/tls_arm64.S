.section .tbss,"awT",%nobits
.p2align 3
.hidden ohos_g
.type ohos_g,%object
.size ohos_g,8
ohos_g: .zero 8
.text
.p2align 2
.globl x_cgo_tlsdesc_g
.hidden x_cgo_tlsdesc_g
.type x_cgo_tlsdesc_g,%function
/* Offset of this thread's slot from TPIDR_EL0 in x0; every other register is kept. */
x_cgo_tlsdesc_g:
	stp x1, x30, [sp, #-16]!
	adrp x0, :tlsdesc:ohos_g
	ldr x1, [x0, :tlsdesc_lo12:ohos_g]
	add x0, x0, :tlsdesc_lo12:ohos_g
	.tlsdesccall ohos_g
	blr x1
	ldp x1, x30, [sp], #16
	ret
.size x_cgo_tlsdesc_g,.-x_cgo_tlsdesc_g
.section .note.GNU-stack,"",%progbits
