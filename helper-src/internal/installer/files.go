package installer

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Standard users can run the IFEO helper but cannot replace it.
const serviceDACL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;BU)"
const serviceFileSDDL = "O:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FRFX;;;BU)"

func installService(source, destination string) error {
	dir := filepath.Dir(destination)
	sd, err := windows.SecurityDescriptorFromString("O:BA" + serviceDACL)
	if err != nil {
		return err
	}
	dirPtr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attrs := windows.SecurityAttributes{SecurityDescriptor: sd}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	if err := windows.CreateDirectory(dirPtr, &attrs); err != nil {
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return err
		}
		if err := checkServiceDirectory(dir); err != nil {
			return err
		}
	}

	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	sd, err = windows.SecurityDescriptorFromString(serviceFileSDDL)
	if err != nil {
		return err
	}
	attrs.SecurityDescriptor = sd
	tempPath := filepath.Join(dir, "service-"+rand.Text()+".exe")
	from, err := windows.UTF16PtrFromString(tempPath)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(from, windows.GENERIC_WRITE, 0, &attrs, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(handle), tempPath)
	defer os.Remove(tempPath)
	_, copyErr := io.Copy(out, in)
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func removeService(path string) error {
	dir := filepath.Dir(path)
	if err := checkServiceDirectory(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Remove(dir)
}

func checkServiceDirectory(dir string) error {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("installation path is not a plain directory")
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) && !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return fmt.Errorf("installation directory is not owned by administrators")
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	actual, err := windows.NewSecurityDescriptor()
	if err != nil {
		return err
	}
	if err := actual.SetDACL(dacl, true, false); err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	if err := actual.SetControl(windows.SE_DACL_PROTECTED, control&windows.SE_DACL_PROTECTED); err != nil {
		return err
	}
	expected, err := windows.SecurityDescriptorFromString(serviceDACL)
	if err != nil {
		return err
	}
	if value := actual.String(); value == "" || value != expected.String() {
		return fmt.Errorf("installation directory has unexpected permissions")
	}
	return nil
}
