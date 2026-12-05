package main
import(
  "log"
  "os"
)
func main(){
	log.SetFlags(0)
	log.SetPrefix("box:")
	if len(os.Args)<4{
		log.Fatal("usage: box run <rootfs> <command> [args...]")
	}
	switch os.Args[1]{
		case "run":
			os.Exit(run(os.Args[2],os.Args[3:]))
		case "child":
			child(os.Args[2],os.Args[3:])
		default:
			log.Fatal("unknown command %q" ,  os.Args[1])
	}
}
